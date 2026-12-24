package server

import (
	"api.codepop.co.rs/internal/billing"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"api.codepop.co.rs/internal/jobs"
)

func (app *application) serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", app.configuration.Port))
	if err != nil {
		return err
	}
	return app.serveListener(ctx, listener)
}

// Bind before launching workers so a failed startup never claims jobs.
func (app *application) serveListener(parent context.Context, listener net.Listener) error {
	srv := &http.Server{
		Addr:              listener.Addr().String(),
		Handler:           app.observed(app.routes()),
		IdleTimeout:       time.Minute,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()
	worker := jobs.Worker{AuditDays: app.configuration.AuditDays, Models: app.models, Sender: app.mailer, Logger: app.logger}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var group sync.WaitGroup
		defer group.Wait()
		if app.configuration.Features["billing"] {
			group.Go(func() {
				billing.Service{Breaker: &app.paddleReads, Models: app.models, Config: app.configuration.Paddle}.Run(ctx, app.logger)
			})
		}
		if os.Getenv("EXTERNAL_WORKER") != "true" {
			worker.Run(ctx)
		}
	}()
	errs := make(chan error, 1)
	go func() { errs <- srv.Serve(listener) }()
	app.logger.Info("server starting", "address", srv.Addr, "environment", app.configuration.Environment)
	select {
	case err := <-errs:
		stop()
		<-done
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		stop()
	}
	deadline, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(deadline); err != nil {
		return err
	}
	select {
	case <-done:
		app.logger.Info("server stopped")
		return nil
	case <-deadline.Done():
		return deadline.Err()
	}
}
