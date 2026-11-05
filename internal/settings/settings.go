package settings

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Keys managed from the admin settings page.
const (
	SiteName       = "site_name"
	SessionTTLDays = "session_ttl_days"
	SecureCookie   = "secure_cookie"
	ClientIPSource = "client_ip_source"
)

// Defaults applied when a key is missing from the database.
var Defaults = map[string]string{
	SiteName:       "DNSMgr",
	SessionTTLDays: "30",
	SecureCookie:   "false",
	ClientIPSource: "REMOTE_ADDR",
}

// Settings is a cached view of the settings table.
type Settings struct {
	pool   *pgxpool.Pool
	mu     sync.RWMutex
	values map[string]string
}

// Load reads every setting into memory.
func Load(ctx context.Context, pool *pgxpool.Pool) (*Settings, error) {
	s := &Settings{pool: pool, values: map[string]string{}}
	rows, err := pool.Query(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		s.values[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

// All returns a copy of every setting.
func (s *Settings) All() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	values := make(map[string]string, len(s.values))
	for key, value := range s.values {
		values[key] = value
	}
	return values
}

func (s *Settings) Get(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if value, ok := s.values[key]; ok {
		return value
	}
	return Defaults[key]
}

func (s *Settings) Int(key string) int {
	value, err := strconv.Atoi(s.Get(key))
	if err != nil {
		return 0
	}
	return value
}

func (s *Settings) Bool(key string) bool {
	value, err := strconv.ParseBool(s.Get(key))
	return err == nil && value
}

// SessionTTL returns the configured login lifetime.
func (s *Settings) SessionTTL() time.Duration {
	days := s.Int(SessionTTLDays)
	if days <= 0 {
		days = 30
	}
	return time.Duration(days) * 24 * time.Hour
}

// Set persists one setting and refreshes the cache.
func (s *Settings) Set(ctx context.Context, key, value string) error {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, value); err != nil {
		return err
	}
	s.mu.Lock()
	s.values[key] = value
	s.mu.Unlock()
	return nil
}
