package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Yeqingky/dnsmgr-go/internal/api"
	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/config"
	"github.com/Yeqingky/dnsmgr-go/internal/db"
	"github.com/Yeqingky/dnsmgr-go/internal/settings"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
	"github.com/Yeqingky/dnsmgr-go/internal/webui"
)

var version = "dev"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	st := store.New(pool)
	sets, err := settings.Load(ctx, pool)
	if err != nil {
		return err
	}
	bootstrapAdmin(ctx, st, cfg)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.New(st, sets, webui.Handler()),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.ListenAndServe()
	}()
	slog.Info("dnsmgr started", "addr", cfg.Addr, "version", version)

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		slog.Info("shutting down")
		return server.Shutdown(shutdownCtx)
	}
}

func bootstrapAdmin(ctx context.Context, st *store.Store, cfg *config.Config) {
	count, err := st.CountUsers(ctx)
	if err != nil {
		slog.Error("failed to count users", "error", err)
		return
	}
	if count > 0 {
		return
	}

	hash, err := auth.HashPassword(cfg.AdminPassword)
	if err != nil {
		slog.Error("failed to hash bootstrap password", "error", err)
		return
	}
	user, err := st.CreateUser(ctx, cfg.AdminUser, hash, store.RoleAdmin)
	if err != nil {
		slog.Error("failed to create bootstrap admin", "error", err)
		return
	}
	if cfg.GeneratedPassword {
		slog.Warn("initial admin created, change this password after login",
			"username", user.Username, "password", cfg.AdminPassword)
	} else {
		slog.Info("initial admin created", "username", user.Username)
	}
}
