package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/pkg/config"
	"github.com/company/llm-gateway/internal/pkg/log"
)

func main() {
	slog.Info("worker starting")
	if err := run(); err != nil {
		slog.Error("worker exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		return err
	}
	log.Init(cfg.Log.Level, cfg.Log.Format)

	pool, err := pgxpool.New(context.Background(), cfg.Database.DSN())
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	defer rdb.Close()

	slog.Info("worker started, waiting for tasks...")
	_ = pool
	_ = rdb

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(time.Duration(cfg.Worker.AggregatorInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-quit:
			slog.Info("shutting down worker")
			return nil
		case <-ticker.C:
			slog.Info("worker heartbeat")
		}
	}
}
