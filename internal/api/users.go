package api

import (
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)
	subPattern      = regexp.MustCompile(`^[a-zA-Z0-9_*-]+(\.[a-zA-Z0-9_*-]+)*$`)
)

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, user store.User) {
	page, size := pageParams(r)
	users, total, err := s.store.ListUsers(r.Context(), r.URL.Query().Get("keyword"), page, size)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, paged(users, total, page, size))
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, target)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, user store.User) {
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     int    `json:"role"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	request.Username = strings.TrimSpace(request.Username)
	if !usernamePattern.MatchString(request.Username) {
		writeError(w, http.StatusBadRequest, "用户名需为 3-32 位字母、数字、下划线、点或连字符")
		return
	}
	if utf8.RuneCountInString(request.Password) < 8 {
		writeError(w, http.StatusBadRequest, "密码至少需要 8 个字符")
		return
	}
	if request.Role != store.RoleAdmin && request.Role != store.RoleUser {
		writeError(w, http.StatusBadRequest, "角色不正确")
		return
	}

	hash, err := auth.HashPassword(request.Password)
	if err != nil {
		storeError(w, err)
		return
	}
	created, err := s.store.CreateUser(r.Context(), request.Username, hash, request.Role)
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusBadRequest, "用户名已存在")
			return
		}
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "user.create", "", created.Username, auth.ClientIP(r))
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	var request struct {
		Role   int `json:"role"`
		Status int `json:"status"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Role != store.RoleAdmin && request.Role != store.RoleUser {
		writeError(w, http.StatusBadRequest, "角色不正确")
		return
	}
	if request.Status != 0 && request.Status != 1 {
		writeError(w, http.StatusBadRequest, "状态不正确")
		return
	}
	if target.ID == user.ID {
		writeError(w, http.StatusBadRequest, "不能修改自己的角色或状态")
		return
	}
	if target.Role == store.RoleAdmin && (request.Role != store.RoleAdmin || request.Status != 1) {
		admins, err := s.store.CountAdmins(r.Context())
		if err != nil {
			storeError(w, err)
			return
		}
		if admins <= 1 {
			writeError(w, http.StatusBadRequest, "不能停用或降级最后一个管理员")
			return
		}
	}
	if err := s.store.UpdateUser(r.Context(), id, request.Role, request.Status); err != nil {
		storeError(w, err)
		return
	}
	if request.Status == 0 {
		_ = s.store.DeleteUserSessions(r.Context(), id)
	}
	s.store.AddLog(r.Context(), user, "user.update", "", target.Username, auth.ClientIP(r))

	updated, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	if id == user.ID {
		writeError(w, http.StatusBadRequest, "不能删除自己")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if target.Role == store.RoleAdmin {
		admins, err := s.store.CountAdmins(r.Context())
		if err != nil {
			storeError(w, err)
			return
		}
		if admins <= 1 {
			writeError(w, http.StatusBadRequest, "不能删除最后一个管理员")
			return
		}
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "user.delete", "", target.Username, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) rotateAPIKey(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	token, err := auth.NewToken()
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.store.SetAPIKey(r.Context(), id, token); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "user.apikey", "", target.Username, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]string{"api_key": token})
}

func (s *Server) getPermissions(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	permissions, err := s.store.ListPermissions(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        target,
		"permissions": permissions,
	})
}

func (s *Server) setPermissions(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	var request struct {
		Permissions []struct {
			Domain string `json:"domain"`
			Sub    string `json:"sub"`
		} `json:"permissions"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}

	permissions := make([]store.Permission, 0, len(request.Permissions))
	seen := map[string]bool{}
	for _, item := range request.Permissions {
		domain := strings.ToLower(strings.TrimSpace(item.Domain))
		sub := strings.TrimSpace(item.Sub)
		if domain == "" {
			writeError(w, http.StatusBadRequest, "域名不能为空")
			return
		}
		if sub != "" && !subPattern.MatchString(sub) {
			writeError(w, http.StatusBadRequest, "子域名格式不正确")
			return
		}
		key := domain + "\x00" + sub
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, err := s.store.GetDomainByName(r.Context(), domain); err != nil {
			writeError(w, http.StatusBadRequest, "域名 "+domain+" 未添加")
			return
		}
		permissions = append(permissions, store.Permission{UserID: id, Domain: domain, Sub: sub})
	}

	if err := s.store.ReplacePermissions(r.Context(), id, permissions); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "user.permissions", "", target.Username, auth.ClientIP(r))

	updated, err := s.store.ListPermissions(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": updated})
}
