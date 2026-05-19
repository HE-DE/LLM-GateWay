package main

import (
	"log/slog"
	"os"
)

func main() {
	slog.Info("worker starting")
	if err := run(); err != nil {
		slog.Error("worker exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	return nil
}
