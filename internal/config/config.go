package config

import (
	"fmt"
	"os"
)

// Config holds bootstrap settings. Everything else lives in the database
// settings table and is managed from the admin UI.
type Config struct {
	Addr        string
	DatabaseURL string
}

// Load reads bootstrap configuration from environment variables.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:        env("DNSMGR_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DNSMGR_DATABASE_URL"),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DNSMGR_DATABASE_URL is required")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
