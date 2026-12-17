// Copyright © 2026-present reepu.com
// SPDX-License-Identifier: Apache-2.0
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/subosito/gotenv"
	"github.com/spf13/viper"
)

// Config Open API 配置
type Config struct {
	Server    ServerConfig     `mapstructure:"server"`
	Database  DatabaseConfig  `mapstructure:"database"`
	Redis     RedisConfig     `mapstructure:"redis"`
	Storage   StorageConfig   `mapstructure:"storage"`
	Logging   LoggingConfig   `mapstructure:"logging"`
	RateLimit RateLimitConfig `mapstructure:"rate_limit"`
}

// 独立指标端口的默认绑定（v1.9.4）。
//
// 与 internal/metrics 包的 DefaultHost / DefaultPort 必须一致 —— 由
// openapi/internal/metrics/server_test.go 的 TestDefaultsMatchConfig 交叉断言，
// 改一处而忘记另一处会让测试立刻失败。
const (
	// DefaultMetricsHost 默认只监听回环地址：/metrics 无鉴权，默认不对外暴露。
	DefaultMetricsHost = "127.0.0.1"
	// DefaultMetricsPort 默认指标端口。
	DefaultMetricsPort = "9090"
)

// ServerConfig 服务配置
type ServerConfig struct {
	Port            string `mapstructure:"port"`
	Mode            string `mapstructure:"mode"`
	ReadTimeout     int    `mapstructure:"read_timeout"`
	WriteTimeout    int    `mapstructure:"write_timeout"`
	ShutdownTimeout int    `mapstructure:"shutdown_timeout"`

	// MetricsHost / MetricsPort：Prometheus `GET /metrics` 的**独立**监听地址（v1.9.4）。
	//
	// v1.9.4 起 `/metrics` 不再挂在主路由上 —— 主端口是对外提供服务的端口，而
	// `/metrics` 没有任何鉴权，挂在主端口等于把运行时/DB/业务计数对外公开。
	// 现在指标由**独立的 http.Server** 单独提供（只注册 `/metrics`，不挂鉴权、
	// 安全头、审计等业务中间件）。
	//
	// 语义：
	//   - MetricsPort = "9090"（默认）等非空且非 "0" 的值 → 在该端口提供 /metrics
	//   - MetricsPort = "" 或 "0" → **关闭**独立指标端口；此时 /metrics 在任何端口
	//     都不可用（主端口也已在 v1.9.4 移除该路由），启动日志会提示
	//   - MetricsHost = "" → 回退 127.0.0.1（默认：只有同机/同 Pod 能抓，不对外暴露）
	//   - MetricsHost = "0.0.0.0" → 监听所有网卡，供跨主机 / K8s 抓取；
	//     因端点无鉴权，必须自行用 NetworkPolicy / 安全组限制来源
	MetricsHost string `mapstructure:"metrics_host"`
	MetricsPort string `mapstructure:"metrics_port"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	// Type 数据库类型（postgres / dm）
	Type            string `mapstructure:"type"`
	Host            string `mapstructure:"host"`
	Port            int    `mapstructure:"port"`
	User            string `mapstructure:"user"`
	Password        string `mapstructure:"password"`
	Name            string `mapstructure:"name"`
	Schema          string `mapstructure:"schema"`   // 达梦模式名（PostgreSQL 忽略）
	SSLMode         string `mapstructure:"ssl_mode"` // PostgreSQL 专用
	MaxOpenConns    int    `mapstructure:"max_open_conns"`
	MaxIdleConns    int    `mapstructure:"max_idle_conns"`
	ConnMaxLifetime int    `mapstructure:"conn_max_lifetime"`
}

// RedisConfig Redis 配置
type RedisConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
	PoolSize int    `mapstructure:"pool_size"`
}

// StorageConfig 文件存储配置
type StorageConfig struct {
	UploadDir         string   `mapstructure:"upload_dir"`
	MaxUploadSizeMB   int64    `mapstructure:"max_upload_size_mb"`
	AllowedExtensions []string `mapstructure:"allowed_extensions"`
}

// LoggingConfig 日志配置
type LoggingConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
	Output string `mapstructure:"output"`
}

// RateLimitConfig 限流配置
type RateLimitConfig struct {
	Enabled        bool `mapstructure:"enabled"`
	RequestsPerMin int  `mapstructure:"requests_per_minute"`
}

// 全局配置实例
var globalConfig *Config

// Load 加载配置
func Load(configPaths ...string) (*Config, error) {
	v := viper.New()

	// 读取 .env 文件（如果存在）
	for _, p := range []string{".", "./config"} {
		envPath := filepath.Join(p, ".env")
		if _, err := os.Stat(envPath); err == nil {
			gotenv.OverLoad(envPath)
			break
		}
	}

	// 设置配置名和类型
	v.SetConfigName("openapi")
	v.SetConfigType("yaml")

	// 添加配置搜索路径（优先级从低到高）
	searchPaths := []string{
		".",
		"./conf",
		"../conf",
		"/etc/contful/",
		"$HOME/.contful/",
	}
	// 添加自定义路径
	if len(configPaths) > 0 {
		searchPaths = append(configPaths, searchPaths...)
	}
	for _, path := range searchPaths {
		v.AddConfigPath(path)
	}

	// 读取环境变量覆盖（通过 readEnvOverrides 统一处理）
	readEnvOverrides(v)

	// 设置默认值
	setDefaults(v)

	// 尝试读取配置文件（忽略不存在的错误）
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
	}

	// 解析配置到结构体
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// 处理字符串切片默认值
	if len(cfg.Storage.AllowedExtensions) == 0 {
		cfg.Storage.AllowedExtensions = []string{
			".jpg", ".jpeg", ".png", ".gif", ".webp",
			".pdf", ".doc", ".docx", ".xls", ".xlsx",
		}
	}

	// 验证配置
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	// 后处理
	cfg.PostLoad()

	globalConfig = &cfg
	return &cfg, nil
}

// Get 获取全局配置
func Get() *Config {
	return globalConfig
}

// Validate 验证配置
func (c *Config) Validate() error {
	if c.Database.Host == "" {
		return fmt.Errorf("database.host is required")
	}
	if c.Database.Name == "" {
		return fmt.Errorf("database.name is required")
	}
	if c.Storage.UploadDir == "" {
		c.Storage.UploadDir = "./uploads"
	}
	return nil
}

// PostLoad 后处理
func (c *Config) PostLoad() {
	// 服务默认值
	if c.Server.Port == "" {
		c.Server.Port = "8081"
	}
	if c.Server.Mode == "" {
		c.Server.Mode = "release"
	}
	if c.Server.ShutdownTimeout == 0 {
		c.Server.ShutdownTimeout = 30
	}

	// 指标监听 host：空值兜底为 127.0.0.1（不对外暴露）。
	// metrics_port **不做**兜底：""/"0" 是「刻意关闭独立指标端口」，兜底会把
	// 用户的「关闭」变成「开启」；默认值只由 setDefaults 提供。
	if c.Server.MetricsHost == "" {
		c.Server.MetricsHost = DefaultMetricsHost
	}

	// 数据库默认值
	if c.Database.Type == "" {
		c.Database.Type = "postgres"
	}
	if c.Database.Port == 0 {
		c.Database.Port = 5432
	}
	if c.Database.SSLMode == "" {
		c.Database.SSLMode = "disable"
	}
	if c.Database.MaxOpenConns == 0 {
		c.Database.MaxOpenConns = 100
	}
	if c.Database.MaxIdleConns == 0 {
		c.Database.MaxIdleConns = 10
	}
	if c.Database.ConnMaxLifetime == 0 {
		c.Database.ConnMaxLifetime = 3600
	}

	// Redis 默认值
	if c.Redis.Port == 0 {
		c.Redis.Port = 6379
	}
	if c.Redis.PoolSize == 0 {
		c.Redis.PoolSize = 100
	}

	// 存储默认值
	if c.Storage.MaxUploadSizeMB == 0 {
		c.Storage.MaxUploadSizeMB = 10
	}

	// 日志默认值
	if c.Logging.Level == "" {
		c.Logging.Level = "info"
	}
	if c.Logging.Format == "" {
		c.Logging.Format = "json"
	}
	if c.Logging.Output == "" {
		c.Logging.Output = "stdout"
	}

	// 限流默认值
	if c.RateLimit.RequestsPerMin == 0 {
		c.RateLimit.RequestsPerMin = 100
	}
}

// GetDSN 获取 PostgreSQL DSN
func (c *DatabaseConfig) GetDSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.Host, c.Port, c.User, c.Password, c.Name, c.SSLMode,
	)
}

// GetAddr 获取 Redis 地址
func (c *RedisConfig) GetAddr() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

// GetMaxUploadSize 获取最大上传大小(字节)
func (c *StorageConfig) GetMaxUploadSize() int64 {
	return c.MaxUploadSizeMB * 1024 * 1024
}

// GetConnMaxLifetime 获取连接最大存活时间
func (c *DatabaseConfig) GetConnMaxLifetime() time.Duration {
	return time.Duration(c.ConnMaxLifetime) * time.Second
}

// IsExtensionAllowed 检查扩展名是否允许
func (c *StorageConfig) IsExtensionAllowed(filename string) bool {
	ext := getExt(filename)
	for _, allowed := range c.AllowedExtensions {
		if strings.EqualFold(ext, allowed) {
			return true
		}
	}
	return false
}

// setDefaults 设置默认值
func setDefaults(v *viper.Viper) {
	// 服务
	v.SetDefault("server.port", "8081")
	v.SetDefault("server.mode", "release")
	v.SetDefault("server.read_timeout", 60)
	v.SetDefault("server.write_timeout", 60)
	v.SetDefault("server.shutdown_timeout", 30)

	// 独立指标端口（v1.9.4）：默认 127.0.0.1:9090 —— 只监听回环地址，
	// 避免 /metrics（无鉴权）跟着主端口一起对外暴露
	v.SetDefault("server.metrics_host", DefaultMetricsHost)
	v.SetDefault("server.metrics_port", DefaultMetricsPort)

	// 数据库
	v.SetDefault("database.type", "postgres")
	v.SetDefault("database.ssl_mode", "disable")
	v.SetDefault("database.max_open_conns", 100)
	v.SetDefault("database.max_idle_conns", 10)
	v.SetDefault("database.conn_max_lifetime", 3600)

	// Redis
	v.SetDefault("redis.port", 6379)
	v.SetDefault("redis.db", 0)
	v.SetDefault("redis.pool_size", 100)

	// 存储
	v.SetDefault("storage.upload_dir", "./uploads")
	v.SetDefault("storage.max_upload_size_mb", 10)

	// 日志
	v.SetDefault("logging.level", "info")
	v.SetDefault("logging.format", "json")
	v.SetDefault("logging.output", "stdout")

	// 限流
	v.SetDefault("rate_limit.enabled", true)
	v.SetDefault("rate_limit.requests_per_minute", 100)
}

// readEnvOverrides 读取环境变量覆盖
func readEnvOverrides(v *viper.Viper) {
	envMappings := map[string]string{
		"DB_HOST":               "database.host",
		"DB_PORT":               "database.port",
		"DB_TYPE":               "database.type",
		"DB_USER":               "database.user",
		"DB_PASSWORD":           "database.password",
		"DB_NAME":               "database.name",
		"DB_SCHEMA":             "database.schema",
		"DB_SSL_MODE":           "database.ssl_mode",
		"REDIS_HOST":            "redis.host",
		"REDIS_PORT":            "redis.port",
		"REDIS_PASSWORD":        "redis.password",
		"REDIS_DB":              "redis.db",
		"SERVER_PORT":           "server.port",
		"METRICS_PORT":          "server.metrics_port",
		"METRICS_HOST":          "server.metrics_host",
		"SECRET":                "security.secret",
		"SECRET_ALGORITHM":      "security.algorithm",
		"STORAGE_DRIVER":        "storage.driver",
		"STORAGE_UPLOAD_DIR":    "storage.upload_dir",
		"STORAGE_MAX_UPLOAD_SIZE_MB": "storage.max_upload_size_mb",
		"STORAGE_BASE_URL":      "storage.base_url",
		"LOG_LEVEL":             "logging.level",
	}

	for envKey, configKey := range envMappings {
		if val := os.Getenv(envKey); val != "" {
			v.Set(configKey, val)
		}
	}
}

// 辅助函数
func getExt(filename string) string {
	i := strings.LastIndex(filename, ".")
	if i == -1 {
		return ""
	}
	return filename[i:]
}
