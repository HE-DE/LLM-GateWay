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

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/control/handler"
	"github.com/company/llm-gateway/internal/pkg/config"
	"github.com/company/llm-gateway/internal/pkg/log"
	"github.com/company/llm-gateway/internal/repo"
)

func main() {
	slog.Info("control starting")
	if err := run(); err != nil {
		slog.Error("control exited", "error", err)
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

	jwtMgr := auth.NewJWTManager(cfg.Control.JWTSecret, 24*time.Hour)

	queryWrapper := repo.New(pool)
	authHandler := handler.NewAuthHandler(queryWrapper, jwtMgr)
	userHandler := handler.NewUserHandler(queryWrapper)

	router := gin.New()
	router.Use(gin.Recovery())

	router.Static("/", "web/dist")
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	router.POST("/api/admin/login", authHandler.Login)

	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	{
		admin.POST("/users", auth.RequireRoles("super_admin", "admin"), userHandler.Create)
		admin.GET("/users", auth.RequireRoles("super_admin", "admin"), userHandler.List)
	}

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Control.Port),
		Handler: router,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		slog.Info("control listening", "port", cfg.Control.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("listen error", "error", err)
		}
	}()

	<-quit
	slog.Info("shutting down control")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}
