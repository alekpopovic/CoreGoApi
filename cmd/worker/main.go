package main

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/database"
	"api.codepop.co.rs/internal/jobs"
	"api.codepop.co.rs/internal/mailer"
	"api.codepop.co.rs/internal/telemetry"
	"context"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

func main() {
	c, err := config.Load(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	db, err := database.Open(c)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	flush, err := telemetry.Start(c.Tracing, "coregoapi-worker", slog.Default())
	if err != nil {
		log.Fatal(err)
	}
	defer flush()
	var wg sync.WaitGroup
	for index := range c.Workers {
		wg.Go(func() {
			m := c.SMTP
			worker := jobs.Worker{AuditDays: c.AuditDays, SkipCleanup: index != 0, Models: data.NewModels(db), Sender: mailer.New(m.Host, m.Port, m.Username, m.Password, m.Sender, c.Brand), Logger: slog.New(slog.NewJSONHandler(os.Stdout, nil))}
			worker.Run(ctx)
		})
	}
	wg.Wait()
}
