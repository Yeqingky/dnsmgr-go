package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/settings"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

type currentUser struct {
	store.User
	APIKey string `json:"api_key"`
}

func (s *Server) publicConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"site_name": s.settings.Get(settings.SiteName),
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := auth.ClientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}

	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	request.Username = strings.TrimSpace(request.Username)
	if request.Username == "" || request.Password == "" {
		writeError(w, http.StatusBadRequest, "请输入用户名和密码")
		return
	}

	user, hash, err := s.store.GetUserByUsername(r.Context(), request.Username)
	if err != nil || !auth.CheckPassword(hash, request.Password) {
		s.limiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if user.Status != 1 {
		writeError(w, http.StatusForbidden, "账号已停用")
		return
	}

	if err := s.sessions.Login(r.Context(), w, r, user); err != nil {
		storeError(w, err)
		return
	}
	s.limiter.reset(ip)
	_ = s.store.TouchLogin(r.Context(), user.ID)
	s.store.AddLog(r.Context(), user, "auth.login", "", "", ip)

	apikey, _ := s.store.GetAPIKey(r.Context(), user.ID)
	writeJSON(w, http.StatusOK, currentUser{User: user, APIKey: apikey})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if user, err := s.sessions.User(r.Context(), r); err == nil {
		s.store.AddLog(r.Context(), user, "auth.logout", "", "", auth.ClientIP(r))
	}
	s.sessions.Logout(r.Context(), w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, user store.User) {
	apikey, _ := s.store.GetAPIKey(r.Context(), user.ID)
	writeJSON(w, http.StatusOK, currentUser{User: user, APIKey: apikey})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, user store.User) {
	var request struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if utf8.RuneCountInString(request.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "新密码至少需要 8 个字符")
		return
	}

	current, hash, err := s.store.GetUserByUsername(r.Context(), user.Username)
	if err != nil {
		storeError(w, err)
		return
	}
	if !auth.CheckPassword(hash, request.OldPassword) {
		writeError(w, http.StatusBadRequest, "当前密码错误")
		return
	}

	newHash, err := auth.HashPassword(request.NewPassword)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.store.UpdatePassword(r.Context(), current.ID, newHash); err != nil {
		storeError(w, err)
		return
	}
	_ = s.store.DeleteUserSessions(r.Context(), current.ID)
	if err := s.sessions.Login(r.Context(), w, r, current); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "auth.password", "", "", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) rotateOwnAPIKey(w http.ResponseWriter, r *http.Request, user store.User) {
	token, err := auth.NewToken()
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.store.SetAPIKey(r.Context(), user.ID, token); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "auth.apikey", "", "", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"api_key": token})
}
