package main

import (
	"api.codepop.co.rs/internal/config"
	"api.codepop.co.rs/internal/database"
	"log"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: migrate up|down")
	}
	c, err := config.Load(nil)
	if err != nil {
		log.Fatal(err)
	}
	if err := database.Migrate(c, os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
