package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/gateway"
	"github.com/company/llm-gateway/internal/gateway/budget"
	"github.com/company/llm-gateway/internal/gateway/circuitbreaker"
	"github.com/company/llm-gateway/internal/gateway/middleware"
	"github.com/company/llm-gateway/internal/gateway/ratelimit"
	"github.com/company/llm-gateway/internal/gateway/stats"
	"github.com/company/llm-gateway/internal/pkg/config"
	secretcrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/pkg/log"
	"github.com/company/llm-gateway/internal/pkg/server"
	"github.com/company/llm-gateway/internal/provider/deepseek"
	"github.com/company/llm-gateway/internal/repo"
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

	queryWrapper := repo.New(pool)
	secretCodec := secretcrypto.NewSecretCodec(cfg.Secret.EncryptionKey)
	gatewayHandler := gateway.NewHandler(gateway.Dependencies{
		Store: queryWrapper,
		ProviderFactory: func(row db.Provider) (gateway.ProviderClient, error) {
			apiKey, err := secretCodec.Decrypt(row.ApiKeyEncrypted)
			if err != nil {
				return nil, err
			}
			return deepseek.NewClient(row.BaseUrl, apiKey, time.Duration(cfg.DeepSeek.Timeout)*time.Second), nil
		},
		RateLimiter:            ratelimit.NewRuntimeLimiter(rdb),
		BudgetService:          budget.NewRuntimeService(queryWrapper, rdb),
		Breaker:                circuitbreaker.NewRuntimeBreaker(rdb, queryWrapper, circuitbreaker.Config{}),
		StatsWriter:            stats.NewRuntimeWriter(rdb),
		DefaultMaxOutputTokens: 1024,
	})

	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/health", server.HealthHandler())
	router.GET("/ready", server.ReadyHandler(pool, rdb))
	v1 := router.Group("/v1")
	v1.Use(middleware.RequestID())
	v1.Use(middleware.KeyAuth(queryWrapper, middleware.NewRedisKeyAuthCache(rdb)))
	v1.GET("/models", gatewayHandler.ListModels)
	v1.POST("/chat/completions", gatewayHandler.ChatCompletions)
	v1.POST("/messages", gatewayHandler.AnthropicMessages)
	v1.POST("/messages/count_tokens", gatewayHandler.AnthropicCountTokens)

	anthropic := router.Group("/anthropic/v1")
	anthropic.Use(middleware.RequestID())
	anthropic.Use(middleware.KeyAuth(queryWrapper, middleware.NewRedisKeyAuthCache(rdb)))
	anthropic.POST("/messages", gatewayHandler.AnthropicMessages)
	anthropic.POST("/messages/count_tokens", gatewayHandler.AnthropicCountTokens)

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Gateway.Port),
		Handler: router,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		slog.Info("gateway listening", "port", cfg.Gateway.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("listen error", "error", err)
		}
	}()

	<-quit
	slog.Info("shutting down gateway")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}
