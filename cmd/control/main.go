package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/control/bootstrap"
	"github.com/company/llm-gateway/internal/control/handler"
	controlmiddleware "github.com/company/llm-gateway/internal/control/middleware"
	gatewaymiddleware "github.com/company/llm-gateway/internal/gateway/middleware"
	"github.com/company/llm-gateway/internal/pkg/config"
	secretcrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/pkg/log"
	"github.com/company/llm-gateway/internal/pkg/server"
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

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	defer rdb.Close()

	jwtMgr := auth.NewJWTManager(cfg.Control.JWTSecret, 24*time.Hour)

	queryWrapper := repo.New(pool)
	if err := bootstrap.EnsureAdmin(context.Background(), queryWrapper, cfg.Bootstrap); err != nil {
		return err
	}

	authHandler := handler.NewAuthHandler(queryWrapper, jwtMgr, handler.NewRedisLoginLimiter(rdb, 5, 15*time.Minute)).
		WithSessionTimeout(handler.SessionTimeoutFromSetting(queryWrapper, 24*time.Hour))
	userHandler := handler.NewUserHandler(queryWrapper)
	roleHandler := handler.NewRoleHandler(queryWrapper)
	keyHandler := handler.NewKeyHandler(queryWrapper, gatewaymiddleware.NewRedisKeyAuthCache(rdb))
	auditHandler := handler.NewAuditHandler(queryWrapper)
	secretCodec := secretcrypto.NewSecretCodec(cfg.Secret.EncryptionKey)
	providerHandler := handler.NewProviderHandler(queryWrapper, secretCodec)
	modelHandler := handler.NewModelHandler(queryWrapper)
	priceHandler := handler.NewPriceHandler(queryWrapper)
	budgetHandler := handler.NewBudgetHandler(queryWrapper)
	usageHandler := handler.NewUsageQueryHandler(rdb, queryWrapper)
	settingsHandler := handler.NewSettingsHandler(queryWrapper)
	exportHandler := handler.NewExportHandler(queryWrapper, handler.ExportHandlerConfig{
		Directory:    cfg.Export.Directory,
		MaxRows:      cfg.Export.MaxRows,
		MaxRangeDays: cfg.Export.MaxRangeDays,
	})

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(controlmiddleware.SecurityHeaders())

	router.GET("/health", server.HealthHandler())
	router.GET("/ready", server.ReadyHandler(pool, rdb))

	loginLimiter := controlmiddleware.NewAdminRateLimiter(rdb, controlmiddleware.AdminRateLimitConfig{
		LimitPerMinute: 20,
	})
	adminLimiter := controlmiddleware.NewAdminRateLimiter(rdb, controlmiddleware.AdminRateLimitConfig{
		LimitPerMinute: 120,
		LimitProvider: func(ctx context.Context) (int64, error) {
			setting, err := queryWrapper.GetSystemSetting(ctx, "admin.rate_limit_per_minute")
			if err != nil {
				return 0, err
			}
			return controlmiddleware.JSONInt(setting.ConfigValue)
		},
	})
	auditLimiter := controlmiddleware.NewAdminRateLimiter(rdb, controlmiddleware.AdminRateLimitConfig{
		LimitPerMinute: 30,
	})
	exportCreateLimiter := controlmiddleware.NewAdminRateLimiter(rdb, controlmiddleware.AdminRateLimitConfig{
		LimitPerMinute: 10,
	})

	router.POST("/api/admin/login", loginLimiter.Require("login"), authHandler.Login)

	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	admin.Use(adminLimiter.Require("user"))
	{
		admin.POST("/users", auth.RequireRoles("super_admin", "admin"), userHandler.Create)
		admin.GET("/users", auth.RequireRoles("super_admin", "admin"), userHandler.List)
		admin.GET("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Get)
		admin.PUT("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Update)
		admin.DELETE("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Delete)
		admin.PUT("/users/:id/roles", auth.RequireRoles("super_admin"), roleHandler.ReplaceUserRoles)
		admin.GET("/roles", auth.RequireRoles("super_admin", "admin"), roleHandler.List)
		admin.POST("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.Create)
		admin.GET("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.List)
		admin.PUT("/keys/:id/permissions", auth.RequireRoles("super_admin", "admin"), keyHandler.UpdatePermissions)
		admin.PUT("/keys/:id/models", auth.RequireRoles("super_admin", "admin"), keyHandler.UpdateModels)
		admin.POST("/keys/:id/rotate", auth.RequireRoles("super_admin", "admin"), keyHandler.Rotate)
		admin.POST("/keys/:id/disable", auth.RequireRoles("super_admin", "admin"), keyHandler.Disable)
		admin.POST("/keys/:id/revoke", auth.RequireRoles("super_admin", "admin"), keyHandler.Revoke)
		admin.GET("/audit", auditLimiter.Require("audit"), auth.RequireRoles("super_admin", "admin"), auditHandler.List)
		admin.GET("/providers", auth.RequireRoles("super_admin", "admin"), providerHandler.List)
		admin.POST("/providers", auth.RequireRoles("super_admin", "admin"), providerHandler.Create)
		admin.PUT("/providers/:id", auth.RequireRoles("super_admin", "admin"), providerHandler.Update)
		admin.GET("/models", auth.RequireRoles("super_admin", "admin"), modelHandler.List)
		admin.POST("/models", auth.RequireRoles("super_admin", "admin"), modelHandler.Create)
		admin.PUT("/models/:id", auth.RequireRoles("super_admin", "admin"), modelHandler.Update)
		admin.DELETE("/models/:id", auth.RequireRoles("super_admin", "admin"), modelHandler.Delete)
		admin.GET("/prices", auth.RequireRoles("super_admin", "admin"), priceHandler.List)
		admin.POST("/prices", auth.RequireRoles("super_admin", "admin"), priceHandler.Create)
		admin.GET("/budgets", auth.RequireRoles("super_admin", "admin"), budgetHandler.List)
		admin.POST("/budgets", auth.RequireRoles("super_admin", "admin"), budgetHandler.Create)
		admin.PUT("/budgets/:id", auth.RequireRoles("super_admin", "admin"), budgetHandler.Update)
		admin.GET("/usage/today", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Today)
		admin.GET("/usage/summary", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Summary)
		admin.GET("/usage/daily", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Daily)
		admin.GET("/usage/breakdown", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Breakdown)
		admin.GET("/usage/events", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Events)
		admin.GET("/usage/trend", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Trend)
		admin.GET("/settings", auth.RequireRoles("super_admin", "admin"), settingsHandler.List)
		admin.PUT("/settings/:key", auth.RequireRoles("super_admin"), settingsHandler.Update)
		admin.POST("/exports", exportCreateLimiter.Require("export_create"), auth.RequireRoles("super_admin", "admin"), exportHandler.Create)
		admin.GET("/exports", auth.RequireRoles("super_admin", "admin"), exportHandler.List)
		admin.GET("/exports/:id", auth.RequireRoles("super_admin", "admin"), exportHandler.Get)
		admin.POST("/exports/:id/cancel", auth.RequireRoles("super_admin", "admin"), exportHandler.Cancel)
		admin.GET("/exports/:id/download", auth.RequireRoles("super_admin", "admin"), exportHandler.Download)
	}

	router.Static("/assets", filepath.Join("web", "dist", "assets"))
	router.GET("/", func(c *gin.Context) {
		c.File(filepath.Join("web", "dist", "index.html"))
	})
	router.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.File(filepath.Join("web", "dist", "index.html"))
	})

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
