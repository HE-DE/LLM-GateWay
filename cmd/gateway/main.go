package main

import (
	"log/slog"
	"os"

	"github.com/company/llm-gateway/internal/pkg/config"
)

func main() {
	slog.Info("gateway starting")
	if err := run(); err != nil {
		slog.Error("gateway exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		return err
	}
	slog.Info("config loaded", "gateway_port", cfg.Gateway.Port)
	return nil
}
