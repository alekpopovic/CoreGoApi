// Command probe checks the container's local readiness endpoint.
package main

import (
	"net/http"
	"os"
	"time"
)

func main() {
	port := os.Getenv("GO_API_PORT")
	if port == "" {
		port = "4000"
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
	res, err := client.Get("http://127.0.0.1:" + port + "/readyz")
	if err != nil {
		os.Exit(1)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		os.Exit(1)
	}
}
