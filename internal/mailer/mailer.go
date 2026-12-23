package mailer

import (
	"bytes"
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

func New(host string, port int, username, password, sender string) Mailer {
	dialer := mail.NewDialer(host, port, username, password)
	dialer.Timeout = 5 * time.Second

	templates := make(map[string]*template.Template)
	for _, name := range []string{"notice.tmpl", "change.tmpl", "user_welcome.tmpl", "token_activation.tmpl", "token_password_reset.tmpl"} {
		templates[name] = template.Must(template.New("email").ParseFS(templateFS, "templates/"+name))
	}
	return Mailer{
		templates: templates,
		dialer:    dialer,
		sender:    sender,
	}
}

func (m Mailer) Send(recipient, templateFile string, data any) error {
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
		err = m.dialer.DialAndSend(msg)
		if nil == err {
			return nil
		}

		if i < 3 {
			time.Sleep(500 * time.Millisecond)
		}
	}

	return err
}
