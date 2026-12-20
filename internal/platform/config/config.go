// Package config loads process configuration from the environment.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	App      App
	HTTP     HTTP
	Database Database
	Auth     Auth
	Admin    Admin
	Object   Object
	MCP      MCP
}

type App struct {
	Env       string
	Version   string
	URL       string
	LogLevel  string
	LogFormat string
}

// MCP configures the Claude (Model Context Protocol) connector.
type MCP struct {
	Enabled          bool
	PublicURL        string // public https origin Claude connects to; falls back to APP_URL
	RedirectHosts    []string // https hosts allowed as OAuth redirect targets
	AllowLoopback    bool     // http://localhost redirects (local development only)
	DailyDraftCap    int
	DailyFinalizeCap int
	DailyShareCap    int
	ToolCallsPerMin  int
	ExtraOrigins     []string
}

type HTTP struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
	MaxBodyBytes    int64
	CORSOrigins     []string
}

type Database struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	AutoMigrate     bool
}

type Auth struct {
	JWTAccessSecret string
	KMSKey          string
	AccessTTL       time.Duration
	RefreshTTL      time.Duration
	GoogleClientID  string
}

// Admin configures the single root (main) admin account created at startup.
// Both Email and Password must be set for the account to be provisioned.
type Admin struct {
	Email    string
	Password string
	Name     string
}

func (a Admin) Enabled() bool { return a.Email != "" && a.Password != "" }

// Object holds S3-compatible object storage configuration (e.g. Railway Storage Buckets).
// Reads S3_* variables first, falling back to Railway's native bucket variable names
// (ENDPOINT, REGION, BUCKET, ACCESS_KEY_ID, SECRET_ACCESS_KEY).
type Object struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	PathStyle bool
}

// Enabled reports whether S3-compatible object storage is configured.
func (o Object) Enabled() bool {
	return o.Bucket != ""
}

func (o Object) validate() error {
	anySet := o.Endpoint != "" || o.Bucket != "" || o.AccessKey != "" || o.SecretKey != ""
	if !anySet {
		return nil
	}
	if o.Endpoint == "" {
		return fmt.Errorf("config: S3_ENDPOINT (or ENDPOINT) is required when object storage is configured")
	}
	if o.Bucket == "" {
		return fmt.Errorf("config: S3_BUCKET (or BUCKET) is required when object storage is configured")
	}
	if o.AccessKey == "" {
		return fmt.Errorf("config: S3_ACCESS_KEY (or ACCESS_KEY_ID) is required when object storage is configured")
	}
	if o.SecretKey == "" {
		return fmt.Errorf("config: S3_SECRET_KEY (or SECRET_ACCESS_KEY) is required when object storage is configured")
	}
	return nil
}

func Load() (Config, error) {
	_ = godotenv.Load()

	httpAddr := env("HTTP_ADDR", "")
	if httpAddr == "" {
		if port := env("PORT", ""); port != "" {
			if strings.HasPrefix(port, ":") {
				httpAddr = port
			} else {
				httpAddr = ":" + port
			}
		} else {
			httpAddr = ":8080"
		}
	}
	appEnv := env("APP_ENV", "local")
	defaultDBURL := ""
	if appEnv == "local" || appEnv == "dev" || appEnv == "test" {
		defaultDBURL = "postgres://treatment:treatment@localhost:5434/treatment_plus?sslmode=disable"
	}

	cfg := Config{
		App: App{
			Env:       appEnv,
			Version:   env("APP_VERSION", "0.0.0"),
			URL:       env("APP_URL", "http://localhost:8080"),
			LogLevel:  env("LOG_LEVEL", "info"),
			LogFormat: env("LOG_FORMAT", "json"),
		},
		HTTP: HTTP{
			Addr:            httpAddr,
			ReadTimeout:     envDuration("HTTP_READ_TIMEOUT", 10*time.Second),
			WriteTimeout:    envDuration("HTTP_WRITE_TIMEOUT", 15*time.Second),
			IdleTimeout:     envDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
			ShutdownTimeout: envDuration("HTTP_SHUTDOWN_TIMEOUT", 15*time.Second),
			MaxBodyBytes:    envInt64("HTTP_MAX_BODY_BYTES", 8<<20),
			CORSOrigins:     splitCSV(env("CORS_ORIGINS", "http://localhost:3000")),
		},
		Database: Database{
			URL:             env("DATABASE_URL", defaultDBURL),
			MaxConns:        int32(envInt("DB_MAX_CONNS", 20)),
			MinConns:        int32(envInt("DB_MIN_CONNS", 2)),
			MaxConnLifetime: envDuration("DB_MAX_CONN_LIFETIME", 45*time.Minute),
			MaxConnIdleTime: envDuration("DB_MAX_CONN_IDLE_TIME", 10*time.Minute),
			AutoMigrate:     envBool("DB_AUTO_MIGRATE", true),
		},
		Auth: Auth{
			JWTAccessSecret: env("JWT_ACCESS_SECRET", ""),
			KMSKey:          env("KMS_KEY", ""),
			AccessTTL:       envDuration("JWT_ACCESS_TTL", 30*24*time.Hour),
			RefreshTTL:      envDuration("JWT_REFRESH_TTL", 30*24*time.Hour),
			GoogleClientID:  env("GOOGLE_CLIENT_ID", "600210257021-svnld2b8ia8mtea4o3bb9igd35dnntsv.apps.googleusercontent.com"),
		},
		Admin: Admin{
			Email:    env("ADMIN_EMAIL", ""),
			Password: env("ADMIN_PASSWORD", ""),
			Name:     env("ADMIN_NAME", "Main Admin"),
		},
		MCP: MCP{
			Enabled:          envBool("MCP_ENABLED", true),
			PublicURL:        env("MCP_PUBLIC_URL", ""),
			RedirectHosts:    splitCSV(env("MCP_REDIRECT_HOSTS", "claude.ai,claude.com")),
			AllowLoopback:    envBool("MCP_ALLOW_LOOPBACK_REDIRECT", appEnv == "local" || appEnv == "dev" || appEnv == "test"),
			DailyDraftCap:    envInt("MCP_DAILY_DRAFT_CAP", 25),
			DailyFinalizeCap: envInt("MCP_DAILY_FINALIZE_CAP", 15),
			DailyShareCap:    envInt("MCP_DAILY_SHARE_CAP", 50),
			ToolCallsPerMin:  envInt("MCP_TOOL_CALLS_PER_MIN", 60),
			ExtraOrigins:     splitCSV(env("MCP_EXTRA_ORIGINS", "")),
		},
		Object: Object{
			Endpoint:  envAny("S3_ENDPOINT", "ENDPOINT", ""),
			Region:    envAny("S3_REGION", "REGION", "auto"),
			Bucket:    envAny("S3_BUCKET", "BUCKET", ""),
			AccessKey: envAny("S3_ACCESS_KEY", "ACCESS_KEY_ID", ""),
			SecretKey: envAny("S3_SECRET_KEY", "SECRET_ACCESS_KEY", ""),
			PathStyle: envBool("S3_PATH_STYLE", false),
		},
	}

	if cfg.Database.URL == "" {
		return Config{}, fmt.Errorf("config: DATABASE_URL is required")
	}
	if err := cfg.Auth.apply(cfg.IsLocal()); err != nil {
		return Config{}, err
	}
	if err := cfg.Object.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

const LocalJWTAccessSecret = "local-dev-jwt-access-secret-min-32b"
const LocalKMSKey = "local-dev-kms-key-must-be-at-least-32b"

func (a *Auth) apply(local bool) error {
	if a.JWTAccessSecret == "" && local {
		a.JWTAccessSecret = LocalJWTAccessSecret
	}
	if len(a.JWTAccessSecret) < 32 {
		return fmt.Errorf("config: JWT_ACCESS_SECRET must be at least 32 bytes")
	}
	if a.KMSKey == "" && local {
		a.KMSKey = LocalKMSKey
	}
	if len(a.KMSKey) < 32 {
		return fmt.Errorf("config: KMS_KEY must be at least 32 bytes")
	}
	return nil
}

// LoadDatabase loads only App and Database settings (for standalone migration tools that do not need API auth secrets).
func LoadDatabase() (Config, error) {
	_ = godotenv.Load()
	appEnv := env("APP_ENV", "local")
	defaultDBURL := ""
	if appEnv == "local" || appEnv == "dev" || appEnv == "test" {
		defaultDBURL = "postgres://treatment:treatment@localhost:5434/treatment_plus?sslmode=disable"
	}
	cfg := Config{
		App: App{
			Env:       appEnv,
			Version:   env("APP_VERSION", "0.0.0"),
			LogLevel:  env("LOG_LEVEL", "info"),
			LogFormat: env("LOG_FORMAT", "json"),
		},
		Database: Database{
			URL:             env("DATABASE_URL", defaultDBURL),
			MaxConns:        int32(envInt("DB_MAX_CONNS", 20)),
			MinConns:        int32(envInt("DB_MIN_CONNS", 2)),
			MaxConnLifetime: envDuration("DB_MAX_CONN_LIFETIME", 45*time.Minute),
			MaxConnIdleTime: envDuration("DB_MAX_CONN_IDLE_TIME", 10*time.Minute),
			AutoMigrate:     envBool("DB_AUTO_MIGRATE", true),
		},
	}
	if cfg.Database.URL == "" {
		return Config{}, fmt.Errorf("config: DATABASE_URL is required")
	}
	return cfg, nil
}

func (c Config) IsLocal() bool { return c.App.Env == "local" || c.App.Env == "dev" || c.App.Env == "test" }

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envAny(primary, secondary, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(primary)); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv(secondary)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envInt64(key string, fallback int64) int64 {
	return int64(envInt(key, int(fallback)))
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func splitCSV(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
