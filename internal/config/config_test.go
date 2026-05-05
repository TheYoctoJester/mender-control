package config

import (
	"strings"
	"testing"
	"time"
)

func validProductionConfig() *Config {
	return &Config{
		Env:      EnvProduction,
		LogLevel: "info",
		Database: DatabaseConfig{
			URL:      "postgres://x/y",
			MaxConns: 25,
		},
		Auth: AuthConfig{
			BcryptCost:           12,
			SessionDuration:      time.Hour,
			RememberMeDuration:   24 * time.Hour,
			SessionSigningKeyB64: "key",
			MasterKeyB64:         "key",
			CookieSecure:         true,
		},
	}
}

func TestConfig_Validate_HappyPath(t *testing.T) {
	c := validProductionConfig()
	if err := c.Validate(); err != nil {
		t.Errorf("expected valid, got %v", err)
	}
}

func TestConfig_Validate_RejectsBadEnv(t *testing.T) {
	c := validProductionConfig()
	c.Env = "bogus"
	if err := c.Validate(); err == nil {
		t.Error("expected error for bogus env")
	}
}

func TestConfig_Validate_DemandsKeysInProduction(t *testing.T) {
	c := validProductionConfig()
	c.Auth.SessionSigningKeyB64 = ""
	c.Auth.MasterKeyB64 = ""
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "session_signing_key") || !strings.Contains(err.Error(), "master_key") {
		t.Errorf("expected both key errors joined, got %v", err)
	}
}

func TestConfig_Validate_AllowsMissingKeysInDevelopment(t *testing.T) {
	c := validProductionConfig()
	c.Env = EnvDevelopment
	c.Auth.SessionSigningKeyB64 = ""
	c.Auth.MasterKeyB64 = ""
	if err := c.Validate(); err != nil {
		t.Errorf("development config should not require keys: %v", err)
	}
}

func TestConfig_Validate_DemandsCookieSecureInProduction(t *testing.T) {
	c := validProductionConfig()
	c.Auth.CookieSecure = false
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for production env with cookie_secure=false")
	}
	if !strings.Contains(err.Error(), "cookie_secure") {
		t.Errorf("expected cookie_secure error, got %v", err)
	}
}

func TestConfig_Validate_AllowsCookieSecureFalseInDevelopment(t *testing.T) {
	c := validProductionConfig()
	c.Env = EnvDevelopment
	c.Auth.CookieSecure = false
	if err := c.Validate(); err != nil {
		t.Errorf("development should allow cookie_secure=false: %v", err)
	}
}

func TestConfig_Validate_RejectsBadBcryptCost(t *testing.T) {
	c := validProductionConfig()
	c.Auth.BcryptCost = 100
	if err := c.Validate(); err == nil {
		t.Error("expected error for out-of-range bcrypt cost")
	}
}

func TestConfig_SlogLevel(t *testing.T) {
	c := validProductionConfig()
	c.LogLevel = "debug"
	if c.SlogLevel().String() != "DEBUG" {
		t.Errorf("expected DEBUG, got %v", c.SlogLevel())
	}
}
