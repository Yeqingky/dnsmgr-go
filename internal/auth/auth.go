package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Yeqingky/dnsmgr-go/internal/store"
	"golang.org/x/crypto/bcrypt"
)

const CookieName = "dnsmgr_session"

// Manager creates and resolves login sessions.
type Manager struct {
	Store  *store.Store
	TTL    func() time.Duration
	Secure func() bool
}

func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func NewToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// Login creates a session and writes the session cookie.
func (m *Manager) Login(ctx context.Context, w http.ResponseWriter, r *http.Request, user store.User) error {
	if err := m.Store.DeleteExpiredSessions(ctx); err != nil {
		return err
	}
	token, err := NewToken()
	if err != nil {
		return err
	}
	ttl := m.TTL()
	secure := m.Secure()
	expires := time.Now().Add(ttl)
	if err := m.Store.CreateSession(ctx, token, user.ID, ClientIP(r), r.UserAgent(), expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// Logout removes the current session and clears the cookie.
func (m *Manager) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(CookieName); err == nil {
		_ = m.Store.DeleteSession(ctx, cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.Secure(),
		SameSite: http.SameSiteLaxMode,
	})
}

var ErrUnauthorized = errors.New("unauthorized")

// User resolves the caller from the API key header or the session cookie.
func (m *Manager) User(ctx context.Context, r *http.Request) (store.User, error) {
	if apikey := strings.TrimSpace(r.Header.Get("X-API-Key")); apikey != "" {
		user, err := m.Store.GetUserByAPIKey(ctx, apikey)
		if err == nil && user.Status == 1 {
			return user, nil
		}
		return store.User{}, ErrUnauthorized
	}

	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		return store.User{}, ErrUnauthorized
	}
	user, err := m.Store.GetSessionUser(ctx, cookie.Value)
	if err != nil {
		return store.User{}, ErrUnauthorized
	}
	return user, nil
}

// ClientIP returns the request peer address without the port.
func ClientIP(r *http.Request) string {
	host := r.RemoteAddr
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	if index := strings.LastIndex(host, ":"); index > 0 {
		host = host[:index]
	}
	return host
}
