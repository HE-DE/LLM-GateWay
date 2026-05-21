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

	"github.com/company/llm-gateway/internal/gateway/budget"
	"github.com/company/llm-gateway/internal/pkg/config"
	"github.com/company/llm-gateway/internal/pkg/log"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/worker"
	"github.com/company/llm-gateway/internal/worker/exporter"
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

	aggregator := worker.NewAggregator(pool, 500)
	queryWrapper := repo.New(pool)
	budgetService := budget.NewRuntimeService(queryWrapper, rdb)
	reconciler := worker.NewReconciler(pool, budgetService, 500)
	partitionManager := worker.NewRuntimePartitionManager(pool, 7)
	exportWorker := exporter.New(queryWrapper, exporter.NewDBQuery(pool), exporter.Config{
		Directory:    cfg.Export.Directory,
		MaxRows:      cfg.Export.MaxRows,
		MaxRangeDays: cfg.Export.MaxRangeDays,
	})
	slog.Info("worker started, waiting for tasks...")
	runWithRedisLock(context.Background(), rdb, "worker:lock:partition", time.Minute, func(ctx context.Context) {
		if err := partitionManager.RunOnce(ctx); err != nil {
			slog.Error("partition manager failed", "error", err)
		}
	})

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(time.Duration(cfg.Worker.AggregatorInterval) * time.Second)
	defer ticker.Stop()
	exportInterval := time.Duration(cfg.Worker.ExportInterval) * time.Second
	if exportInterval <= 0 {
		exportInterval = 30 * time.Second
	}
	exportTicker := time.NewTicker(exportInterval)
	defer exportTicker.Stop()

	for {
		select {
		case <-quit:
			slog.Info("shutting down worker")
			return nil
		case <-ticker.C:
			runWithRedisLock(context.Background(), rdb, "worker:lock:aggregator", time.Minute, func(ctx context.Context) {
				if processed, err := aggregator.RunOnce(ctx, time.Now().Add(-24*time.Hour), time.Now().Add(time.Minute)); err != nil {
					slog.Error("aggregator failed", "error", err)
				} else {
					slog.Info("aggregator completed", "processed", processed)
				}
			})
			runWithRedisLock(context.Background(), rdb, "worker:lock:reconciliation", time.Minute, func(ctx context.Context) {
				if processed, err := reconciler.RunOnce(ctx, time.Now().Add(-24*time.Hour), time.Now().Add(time.Minute)); err != nil {
					slog.Error("reconciliation failed", "error", err)
				} else {
					slog.Info("reconciliation completed", "processed", processed)
				}
			})
			runWithRedisLock(context.Background(), rdb, "worker:lock:partition", time.Minute, func(ctx context.Context) {
				if err := partitionManager.RunOnce(ctx); err != nil {
					slog.Error("partition manager failed", "error", err)
				}
			})
		case <-exportTicker.C:
			runWithRedisLock(context.Background(), rdb, "worker:lock:exporter", time.Minute, func(ctx context.Context) {
				if processed, err := exportWorker.RunOnce(ctx); err != nil {
					slog.Error("exporter failed", "error", err)
				} else if processed > 0 {
					slog.Info("exporter completed", "processed", processed)
				}
			})
		}
	}
}

func runWithRedisLock(ctx context.Context, rdb *redis.Client, key string, ttl time.Duration, fn func(context.Context)) {
	locked, err := rdb.SetNX(ctx, key, "1", ttl).Result()
	if err != nil || !locked {
		return
	}
	defer rdb.Del(ctx, key)
	fn(ctx)
}
