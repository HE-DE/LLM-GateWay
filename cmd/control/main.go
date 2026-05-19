package main

import (
	"log/slog"
	"os"
)

func main() {
	slog.Info("control starting")
	if err := run(); err != nil {
		slog.Error("control exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	return nil
}
