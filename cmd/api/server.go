package main

import (
	"fmt"
	"net/http"
	"time"
)

func (app *application) serve() error {
	nextRequestID := func() string {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", app.configuration.port),
		Handler:      tracing(nextRequestID)(logging(app.logger)(app.routes())),
		IdleTimeout:  time.Minute,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	app.logger.Printf("starting %s server on %s", app.configuration.environment, srv.Addr)

	return srv.ListenAndServe()
}
