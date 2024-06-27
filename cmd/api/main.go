package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

const version string = "0.0.1"

type configuration struct {
	port        int
	environment string
}

type application struct {
	configuration configuration
	logger        *log.Logger
}

func main() {
	var conf configuration

	flag.IntVar(&conf.port, "port", 4000, "API server port")
	flag.StringVar(&conf.environment, "env", "development", "Environment (development|staging|production)")
	flag.Parse()

	logger := log.New(os.Stdout, "", log.Ldate|log.Ltime)

	app := &application{
		configuration: conf,
		logger:        logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/healthcheck", app.healthcheckHandler)

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", conf.port),
		Handler:      mux,
		IdleTimeout:  time.Minute,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	logger.Printf("starting %s server on %s", conf.environment, srv.Addr)
	err := srv.ListenAndServe()
	logger.Fatal(err)
}
