package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	Gateway   GatewayConfig   `mapstructure:"gateway"`
	Control   ControlConfig   `mapstructure:"control"`
	Worker    WorkerConfig    `mapstructure:"worker"`
	Export    ExportConfig    `mapstructure:"export"`
	Database  DatabaseConfig  `mapstructure:"database"`
	Redis     RedisConfig     `mapstructure:"redis"`
	DeepSeek  DeepSeekConfig  `mapstructure:"deepseek"`
	Secret    SecretConfig    `mapstructure:"secret"`
	Log       LogConfig       `mapstructure:"log"`
	Bootstrap BootstrapConfig `mapstructure:"bootstrap"`
}

type GatewayConfig struct {
	Port int `mapstructure:"port"`
}

type ControlConfig struct {
	Port      int    `mapstructure:"port"`
	JWTSecret string `mapstructure:"jwt_secret"`
}

type WorkerConfig struct {
	AggregatorInterval     int `mapstructure:"aggregator_interval_sec"`
	ReconciliationInterval int `mapstructure:"reconciliation_interval_sec"`
	ExportInterval         int `mapstructure:"export_interval_sec"`
}

type ExportConfig struct {
	Directory    string `mapstructure:"directory"`
	MaxRows      int    `mapstructure:"max_rows"`
	MaxRangeDays int    `mapstructure:"max_range_days"`
}

type DatabaseConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	DBName   string `mapstructure:"dbname"`
	SSLMode  string `mapstructure:"sslmode"`
}

func (d DatabaseConfig) DSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=%s",
		d.User, d.Password, d.Host, d.Port, d.DBName, d.SSLMode)
}

type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

type DeepSeekConfig struct {
	BaseURL string `mapstructure:"base_url"`
	APIKey  string `mapstructure:"api_key"`
	Timeout int    `mapstructure:"timeout_sec"`
}

type SecretConfig struct {
	EncryptionKey string `mapstructure:"encryption_key"`
}

type LogConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

type BootstrapConfig struct {
	AdminUsername string `mapstructure:"admin_username"`
	AdminPassword string `mapstructure:"admin_password"`
	AdminEmail    string `mapstructure:"admin_email"`
}

func Load(path string) (*Config, error) {
	v := viper.New()
	v.SetConfigFile(path)
	v.SetEnvPrefix("LLM_GATEWAY")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetDefault("gateway.port", 10080)
	v.SetDefault("control.port", 10086)
	v.SetDefault("worker.aggregator_interval_sec", 300)
	v.SetDefault("worker.reconciliation_interval_sec", 600)
	v.SetDefault("worker.export_interval_sec", 30)
	v.SetDefault("export.directory", "data/exports")
	v.SetDefault("export.max_rows", 100000)
	v.SetDefault("export.max_range_days", 366)
	v.SetDefault("database.host", "localhost")
	v.SetDefault("database.port", 5432)
	v.SetDefault("database.sslmode", "disable")
	v.SetDefault("redis.addr", "localhost:6379")
	v.SetDefault("redis.db", 0)
	v.SetDefault("deepseek.timeout_sec", 60)
	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "json")

	for _, key := range []string{
		"gateway.port",
		"control.port",
		"control.jwt_secret",
		"worker.aggregator_interval_sec",
		"worker.reconciliation_interval_sec",
		"worker.export_interval_sec",
		"export.directory",
		"export.max_rows",
		"export.max_range_days",
		"database.host",
		"database.port",
		"database.user",
		"database.password",
		"database.dbname",
		"database.sslmode",
		"redis.addr",
		"redis.password",
		"redis.db",
		"deepseek.base_url",
		"deepseek.api_key",
		"deepseek.timeout_sec",
		"secret.encryption_key",
		"log.level",
		"log.format",
		"bootstrap.admin_username",
		"bootstrap.admin_password",
		"bootstrap.admin_email",
	} {
		if err := v.BindEnv(key); err != nil {
			return nil, fmt.Errorf("bind env %s: %w", key, err)
		}
	}

	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read config: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	if cfg.Secret.EncryptionKey == "" {
		cfg.Secret.EncryptionKey = cfg.DeepSeek.APIKey
	}
	return &cfg, nil
}
