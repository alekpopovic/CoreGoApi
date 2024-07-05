package main

import (
	"log"

	"api.codepop.co.rs/internal/data"
)

const (
	version      string = "0.0.1"
	requestIDKey int    = 0
)

type configuration struct {
	port        int
	environment string
	db          struct {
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
}

type application struct {
	configuration configuration
	logger        *log.Logger
	models        data.Models
}
