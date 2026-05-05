// Package config loads runtime configuration from environment variables, an
// optional YAML overlay, and a small set of CLI flags. Precedence
// (high → low) is: flags, env vars, YAML file, compiled-in defaults.
//
// See docs/planning/09-conventions.md §3.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"gopkg.in/yaml.v3"
)

type Env string

const (
	EnvDevelopment Env = "development"
	EnvProduction  Env = "production"
	EnvTest        Env = "test"
)

type Config struct {
	Env           Env                 `yaml:"env"             env:"MENDER_CONTROL_ENV"            envDefault:"production"`
	LogLevel      string              `yaml:"log_level"       env:"MENDER_CONTROL_LOG_LEVEL"      envDefault:"info"`
	Listen        ListenConfig        `yaml:"listen"`
	Database      DatabaseConfig      `yaml:"database"`
	Auth          AuthConfig          `yaml:"auth"`
	Observability ObservabilityConfig `yaml:"observability"`
	SMTP          SMTPConfig          `yaml:"smtp"`
}

type ListenConfig struct {
	Addr        string        `yaml:"addr"            env:"MENDER_CONTROL_LISTEN_ADDR"           envDefault:":8080"`
	MetricsAddr string        `yaml:"metrics_addr"    env:"MENDER_CONTROL_METRICS_ADDR"          envDefault:":9090"`
	ReadTimeout time.Duration `yaml:"read_timeout"    env:"MENDER_CONTROL_LISTEN_READ_TIMEOUT"   envDefault:"30s"`
	WriteTimeout time.Duration `yaml:"write_timeout"   env:"MENDER_CONTROL_LISTEN_WRITE_TIMEOUT"  envDefault:"30s"`
	IdleTimeout time.Duration `yaml:"idle_timeout"    env:"MENDER_CONTROL_LISTEN_IDLE_TIMEOUT"   envDefault:"60s"`
	MaxBodyBytes int64        `yaml:"max_body_bytes"  env:"MENDER_CONTROL_LISTEN_MAX_BODY_BYTES" envDefault:"1048576"`
}

type DatabaseConfig struct {
	URL      string `yaml:"url"       env:"MENDER_CONTROL_DATABASE_URL,required"`
	MaxConns int32  `yaml:"max_conns" env:"MENDER_CONTROL_DB_MAX_CONNS" envDefault:"25"`
	AppName  string `yaml:"app_name"  env:"MENDER_CONTROL_DB_APP_NAME" envDefault:"mender-control"`
}

type AuthConfig struct {
	BcryptCost            int           `yaml:"bcrypt_cost"             env:"MENDER_CONTROL_BCRYPT_COST"                envDefault:"12"`
	SessionDuration       time.Duration `yaml:"session_duration"        env:"MENDER_CONTROL_SESSION_DURATION"           envDefault:"24h"`
	RememberMeDuration    time.Duration `yaml:"remember_me_duration"    env:"MENDER_CONTROL_REMEMBER_ME_DURATION"       envDefault:"720h"`
	SessionSigningKeyB64  string        `yaml:"-"                       env:"MENDER_CONTROL_SESSION_SIGNING_KEY"`
	MasterKeyB64          string        `yaml:"-"                       env:"MENDER_CONTROL_MASTER_KEY"`
	CookieSecure          bool          `yaml:"cookie_secure"           env:"MENDER_CONTROL_COOKIE_SECURE"              envDefault:"true"`
	CookieDomain          string        `yaml:"cookie_domain"           env:"MENDER_CONTROL_COOKIE_DOMAIN"`
	SessionCleanupPeriod  time.Duration `yaml:"session_cleanup_period"  env:"MENDER_CONTROL_SESSION_CLEANUP_PERIOD"     envDefault:"5m"`
}

type ObservabilityConfig struct {
	OTLPEndpoint     string `yaml:"otlp_endpoint"      env:"MENDER_CONTROL_OTEL_EXPORTER_OTLP_ENDPOINT"`
	ServiceName      string `yaml:"service_name"       env:"MENDER_CONTROL_OTEL_SERVICE_NAME"     envDefault:"mender-control"`
}

type SMTPConfig struct {
	Host     string `yaml:"host"     env:"MENDER_CONTROL_SMTP_HOST"`
	Port     int    `yaml:"port"     env:"MENDER_CONTROL_SMTP_PORT"     envDefault:"587"`
	Username string `yaml:"username" env:"MENDER_CONTROL_SMTP_USERNAME"`
	Password string `yaml:"-"        env:"MENDER_CONTROL_SMTP_PASSWORD"`
	From     string `yaml:"from"     env:"MENDER_CONTROL_SMTP_FROM"`
}

// LoadOptions narrows the Load surface for tests.
type LoadOptions struct {
	YAMLPath string // optional path to a YAML overlay; "" disables it.
}

// Load reads the configuration. Flags override env vars, env vars override
// the YAML overlay, and the YAML overlay overrides the compiled defaults.
func Load(opts LoadOptions) (*Config, error) {
	cfg := &Config{}

	if opts.YAMLPath != "" {
		raw, err := os.ReadFile(opts.YAMLPath)
		if err != nil {
			return nil, fmt.Errorf("reading yaml overlay %s: %w", opts.YAMLPath, err)
		}
		if err := yaml.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("parsing yaml overlay: %w", err)
		}
	}

	if err := env.ParseWithOptions(cfg, env.Options{}); err != nil {
		return nil, fmt.Errorf("loading env vars: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate runs cross-field validation and returns a joined error covering
// every problem found (rather than failing fast).
func (c *Config) Validate() error {
	var errs []error

	switch c.Env {
	case EnvDevelopment, EnvProduction, EnvTest:
	default:
		errs = append(errs, fmt.Errorf("env: must be one of development, production, test (got %q)", c.Env))
	}

	if c.Database.URL == "" {
		errs = append(errs, errors.New("database.url: required"))
	}
	if c.Database.MaxConns <= 0 {
		errs = append(errs, fmt.Errorf("database.max_conns: must be > 0 (got %d)", c.Database.MaxConns))
	}

	if c.Auth.BcryptCost < 4 || c.Auth.BcryptCost > 31 {
		errs = append(errs, fmt.Errorf("auth.bcrypt_cost: must be in [4,31] (got %d)", c.Auth.BcryptCost))
	}
	if c.Auth.SessionDuration <= 0 {
		errs = append(errs, errors.New("auth.session_duration: must be positive"))
	}

	if c.Env == EnvProduction {
		if c.Auth.SessionSigningKeyB64 == "" {
			errs = append(errs, errors.New("auth.session_signing_key: required in production"))
		}
		if c.Auth.MasterKeyB64 == "" {
			errs = append(errs, errors.New("auth.master_key: required in production"))
		}
		// Refuse plaintext cookies in production. Without this guard
		// an operator can set MENDER_CONTROL_ENV=production AND
		// MENDER_CONTROL_COOKIE_SECURE=false (e.g. when bringing up
		// a dev preview behind a real DNS name) and the binary will
		// happily ship session cookies over HTTP. The env-default is
		// already "true"; this Validate() catches the explicit
		// override.
		if !c.Auth.CookieSecure {
			errs = append(errs, errors.New(
				"auth.cookie_secure: must be true in production "+
					"(set MENDER_CONTROL_COOKIE_SECURE=true or run behind HTTPS termination)"))
		}
	}

	if _, err := parseLogLevel(c.LogLevel); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

// SlogLevel returns the slog.Level corresponding to the configured log level
// string. Validate() rejects unknown values, so callers may treat this as
// infallible after Validate.
func (c *Config) SlogLevel() slog.Level {
	lvl, err := parseLogLevel(c.LogLevel)
	if err != nil {
		return slog.LevelInfo
	}
	return lvl
}

func parseLogLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("log_level: unknown value %q", s)
	}
}
