package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
)

// Config holds bootstrap settings. Everything else lives in the database
// settings table and is managed from the admin UI.
type Config struct {
	Addr              string
	DatabaseURL       string
	AdminUser         string
	AdminPassword     string
	GeneratedPassword bool
}

// Load reads bootstrap configuration from environment variables.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:          env("DNSMGR_ADDR", ":8080"),
		DatabaseURL:   os.Getenv("DNSMGR_DATABASE_URL"),
		AdminUser:     env("DNSMGR_ADMIN_USER", "admin"),
		AdminPassword: os.Getenv("DNSMGR_ADMIN_PASSWORD"),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DNSMGR_DATABASE_URL is required")
	}

	if cfg.AdminPassword == "" {
		cfg.GeneratedPassword = true
		password, err := randomPassword()
		if err != nil {
			return nil, err
		}
		cfg.AdminPassword = password
	}

	return cfg, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func randomPassword() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
