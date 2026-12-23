package main

import (
	"log"
	"sync"

	"api.codepop.co.rs/internal/data"
	"api.codepop.co.rs/internal/mailer"
)

const (
	version      string = "0.0.1"
	requestIDKey int    = 0
)

type configuration struct {
	port         int
	environment  string
	origins      []string
	trustedProxy string
	db           struct {
		dsn          string
		maxOpenConns int
		maxIdleConns int
		maxIdleTime  string
	}
	limiter struct {
		rps     float64
		burst   int
		enabled bool
	}
	smtp struct {
		host     string
		port     int
		username string
		password string
		sender   string
	}
}

type application struct {
	configuration configuration
	logger        *log.Logger
	models        data.Models
	mailer        mailer.Mailer
	wg            sync.WaitGroup
}
