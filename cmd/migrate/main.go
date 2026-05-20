package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/company/llm-gateway/internal/pkg/config"
	"github.com/company/llm-gateway/internal/pkg/log"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migration failed", "error", err)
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

	applied, err := initialSchemaApplied(context.Background(), pool)
	if err != nil {
		return err
	}
	if applied {
		slog.Info("initial schema already applied")
		return nil
	}

	sqlBytes, err := os.ReadFile(filepath.Join("migrations", "000001_initial_schema.up.sql"))
	if err != nil {
		return fmt.Errorf("read initial migration: %w", err)
	}
	if _, err := pool.Exec(context.Background(), string(sqlBytes)); err != nil {
		return fmt.Errorf("apply initial migration: %w", err)
	}
	slog.Info("initial schema applied")
	return nil
}

func initialSchemaApplied(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var exists bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name = 'users'
		)
	`).Scan(&exists)
	if err == nil {
		return exists, nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) || errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return false, fmt.Errorf("check initial schema: %w", err)
}
