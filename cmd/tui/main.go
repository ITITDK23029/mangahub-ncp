// Command tui is the MangaHub terminal client (tview). It talks to the Gin
// backend over HTTP; TCP, UDP and WebSocket features are added in later steps.
package main

import (
	"fmt"
	"os"
)

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	api := newAPIClient(getenv("BACKEND_URL", "http://localhost:8080"))
	t := newTUI(api)
	if err := t.app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tui error:", err)
		os.Exit(1)
	}
}
