package mailer

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"time"

	"github.com/go-mail/mail/v2"
)

//go:embed templates/*
var templateFS embed.FS

type Mailer struct {
	dialer    *mail.Dialer
	sender    string
	templates map[string]*template.Template
}

func New(host string, port int, username, password, sender, brand string) Mailer {
	dialer := mail.NewDialer(host, port, username, password)
	dialer.Timeout = 5 * time.Second

	templates := make(map[string]*template.Template)
	for _, name := range []string{"notice.tmpl", "change.tmpl", "user_welcome.tmpl", "token_activation.tmpl", "token_password_reset.tmpl"} {
		for _, prefix := range []string{"", "sr_"} {
			file := prefix + name
			templates[file] = template.Must(template.New("email").Funcs(template.FuncMap{"brand": func() string { return brand }}).ParseFS(templateFS, "templates/"+file))
		}
	}
	return Mailer{
		templates: templates,
		dialer:    dialer,
		sender:    sender,
	}
}

func (m Mailer) Send(recipient, templateFile string, data any) error {
	return m.SendContext(context.Background(), recipient, templateFile, data)
}

// SendContext finishes an in-flight SMTP exchange but stops retries on shutdown.
func (m Mailer) SendContext(ctx context.Context, recipient, templateFile string, data any) error {
	tmpl, ok := m.templates[templateFile]
	if !ok {
		return errors.New("unknown mail template")
	}
	subject := new(bytes.Buffer)
	err := tmpl.ExecuteTemplate(subject, "subject", data)
	if err != nil {
		return err
	}

	plainBody := new(bytes.Buffer)
	err = tmpl.ExecuteTemplate(plainBody, "plainBody", data)
	if err != nil {
		return err
	}

	htmlBody := new(bytes.Buffer)
	err = tmpl.ExecuteTemplate(htmlBody, "htmlBody", data)
	if err != nil {
		return err
	}

	msg := mail.NewMessage()
	msg.SetHeader("To", recipient)
	msg.SetHeader("From", m.sender)
	msg.SetHeader("Subject", subject.String())
	msg.SetBody("text/plain", plainBody.String())
	msg.AddAlternative("text/html", htmlBody.String())

	for i := 1; i <= 3; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err = m.dialer.DialAndSend(msg)
		if nil == err {
			return nil
		}

		if i < 3 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
	}

	return err
}
