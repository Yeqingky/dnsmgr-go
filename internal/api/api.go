package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/clientip"
	"github.com/Yeqingky/dnsmgr-go/internal/dnsprovider"
	"github.com/Yeqingky/dnsmgr-go/internal/settings"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
	"github.com/jackc/pgx/v5/pgconn"
)

// Server wires the HTTP API to the store and DNS providers.
type Server struct {
	store      *store.Store
	sessions   *auth.Manager
	providers  *dnsprovider.Registry
	static     http.Handler
	limiter    *loginLimiter
	settings   *settings.Settings
	handler    http.Handler
	setupMu    sync.Mutex
	setupToken string
}

func New(st *store.Store, sets *settings.Settings, static http.Handler, setupToken string) *Server {
	s := &Server{
		store:      st,
		providers:  dnsprovider.NewRegistry(),
		static:     static,
		limiter:    newLoginLimiter(10, 5*time.Minute),
		settings:   sets,
		setupToken: setupToken,
	}
	s.sessions = &auth.Manager{
		Store:    st,
		TTL:      sets.SessionTTL,
		Secure:   func() bool { return sets.Bool(settings.SecureCookie) },
		ClientIP: s.clientIP,
	}
	s.handler = s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/config", s.publicConfig)
	mux.HandleFunc("GET /api/auth/setup", s.setupStatus)
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.authed(s.me))
	mux.HandleFunc("PUT /api/auth/password", s.authed(s.changePassword))
	mux.HandleFunc("POST /api/auth/apikey", s.authed(s.rotateOwnAPIKey))

	mux.HandleFunc("GET /api/providers", s.authed(s.listProviders))
	mux.HandleFunc("GET /api/dashboard", s.authed(s.dashboard))

	mux.HandleFunc("GET /api/accounts", s.admin(s.listAccounts))
	mux.HandleFunc("POST /api/accounts", s.admin(s.createAccount))
	mux.HandleFunc("GET /api/accounts/{id}", s.admin(s.getAccount))
	mux.HandleFunc("PUT /api/accounts/{id}", s.admin(s.updateAccount))
	mux.HandleFunc("DELETE /api/accounts/{id}", s.admin(s.deleteAccount))
	mux.HandleFunc("GET /api/accounts/{id}/remote-domains", s.admin(s.remoteDomains))

	mux.HandleFunc("GET /api/domains", s.authed(s.listDomains))
	mux.HandleFunc("POST /api/domains", s.admin(s.createDomain))
	mux.HandleFunc("GET /api/domains/options", s.admin(s.domainOptions))
	mux.HandleFunc("GET /api/domains/{id}", s.authed(s.getDomain))
	mux.HandleFunc("DELETE /api/domains/{id}", s.admin(s.deleteDomain))

	mux.HandleFunc("GET /api/domains/{id}/records", s.authed(s.listRecords))
	mux.HandleFunc("POST /api/domains/{id}/records", s.authed(s.createRecord))
	mux.HandleFunc("PUT /api/domains/{id}/records/{rid}", s.authed(s.updateRecord))
	mux.HandleFunc("DELETE /api/domains/{id}/records/{rid}", s.authed(s.deleteRecord))

	mux.HandleFunc("GET /api/users", s.admin(s.listUsers))
	mux.HandleFunc("POST /api/users", s.admin(s.createUser))
	mux.HandleFunc("GET /api/users/{id}", s.admin(s.getUser))
	mux.HandleFunc("PUT /api/users/{id}", s.admin(s.updateUser))
	mux.HandleFunc("DELETE /api/users/{id}", s.admin(s.deleteUser))
	mux.HandleFunc("POST /api/users/{id}/apikey", s.admin(s.rotateAPIKey))
	mux.HandleFunc("GET /api/users/{id}/permissions", s.admin(s.getPermissions))
	mux.HandleFunc("PUT /api/users/{id}/permissions", s.admin(s.setPermissions))

	mux.HandleFunc("GET /api/logs", s.authed(s.listLogs))

	mux.HandleFunc("GET /api/settings", s.admin(s.getSettings))
	mux.HandleFunc("GET /api/settings/client-ip-sources", s.admin(s.clientIPSources))
	mux.HandleFunc("PUT /api/settings", s.admin(s.updateSettings))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "接口不存在")
	})
	mux.Handle("/", s.static)

	return requestLogger(securityHeaders(mux))
}

type authedHandler func(http.ResponseWriter, *http.Request, store.User)

func (s *Server) authed(handler authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessions.User(r.Context(), r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		handler(w, r, user)
	}
}

func (s *Server) admin(handler authedHandler) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, user store.User) {
		if user.Role != store.RoleAdmin {
			writeError(w, http.StatusForbidden, "需要管理员权限")
			return
		}
		handler(w, r, user)
	})
}

func (s *Server) providerFor(account store.Account) (dnsprovider.Provider, error) {
	return s.providers.New(account.Type, account.Config)
}

func (s *Server) clientIP(r *http.Request) string {
	return clientip.Resolve(r, s.settings.Get(settings.ClientIPSource))
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		slog.Debug("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "请求数据格式错误")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "请求数据格式错误")
		return false
	}
	return true
}

func pathID(r *http.Request, key string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func pageParams(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}

func paged[T any](items []T, total, page, size int) map[string]any {
	if items == nil {
		items = []T{}
	}
	return map[string]any{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": size,
	}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func storeError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "资源不存在")
		return
	}
	slog.Error("storage error", "error", err)
	writeError(w, http.StatusInternalServerError, "服务暂时不可用")
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	limit    int
	window   time.Duration
}

func newLoginLimiter(limit int, window time.Duration) *loginLimiter {
	return &loginLimiter{attempts: map[string][]time.Time{}, limit: limit, window: window}
}

func (l *loginLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	kept := l.attempts[key][:0]
	for _, attempt := range l.attempts[key] {
		if now.Sub(attempt) < l.window {
			kept = append(kept, attempt)
		}
	}
	l.attempts[key] = kept
	return len(kept) < l.limit
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempts[key] = append(l.attempts[key], time.Now())
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}
