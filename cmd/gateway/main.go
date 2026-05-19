package main

import (
	"log/slog"
	"os"
)

func main() {
	slog.Info("gateway starting")
	if err := run(); err != nil {
		slog.Error("gateway exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	return nil
}
