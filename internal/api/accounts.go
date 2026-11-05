package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/dnsprovider"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request, user store.User) {
	writeJSON(w, http.StatusOK, s.providers.Metas())
}

func (s *Server) sanitizeAccount(account store.Account) store.Account {
	meta, ok := s.providers.Meta(account.Type)
	if !ok {
		return account
	}
	config := make(map[string]string, len(meta.Fields))
	for _, field := range meta.Fields {
		value := account.Config[field.Key]
		if field.Secret {
			value = ""
		}
		config[field.Key] = value
	}
	account.Config = config
	return account
}

func validateAccountConfig(meta dnsprovider.Meta, config map[string]string) string {
	for _, field := range meta.Fields {
		if field.Required && strings.TrimSpace(config[field.Key]) == "" {
			return field.Label + " 不能为空"
		}
	}
	return ""
}

func filterAccountConfig(meta dnsprovider.Meta, config map[string]string) map[string]string {
	filtered := make(map[string]string, len(meta.Fields))
	for _, field := range meta.Fields {
		filtered[field.Key] = strings.TrimSpace(config[field.Key])
	}
	return filtered
}

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request, user store.User) {
	page, size := pageParams(r)
	accounts, total, err := s.store.ListAccounts(r.Context(), r.URL.Query().Get("keyword"), page, size)
	if err != nil {
		storeError(w, err)
		return
	}
	for index := range accounts {
		accounts[index] = s.sanitizeAccount(accounts[index])
	}
	writeJSON(w, http.StatusOK, paged(accounts, total, page, size))
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.sanitizeAccount(account))
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request, user store.User) {
	var request struct {
		Type   string            `json:"type"`
		Name   string            `json:"name"`
		Config map[string]string `json:"config"`
		Remark string            `json:"remark"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		writeError(w, http.StatusBadRequest, "名称不能为空")
		return
	}
	meta, ok := s.providers.Meta(request.Type)
	if !ok {
		writeError(w, http.StatusBadRequest, "不支持的平台类型")
		return
	}
	config := filterAccountConfig(meta, request.Config)
	if message := validateAccountConfig(meta, config); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}

	account, err := s.store.CreateAccount(r.Context(), meta.Type, request.Name, strings.TrimSpace(request.Remark), config)
	if err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "account.create", "", request.Name, auth.ClientIP(r))
	writeJSON(w, http.StatusCreated, s.sanitizeAccount(account))
}

func (s *Server) updateAccount(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	existing, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	var request struct {
		Name   string            `json:"name"`
		Config map[string]string `json:"config"`
		Remark string            `json:"remark"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		writeError(w, http.StatusBadRequest, "名称不能为空")
		return
	}
	meta, ok := s.providers.Meta(existing.Type)
	if !ok {
		writeError(w, http.StatusBadRequest, "不支持的平台类型")
		return
	}
	config := filterAccountConfig(meta, request.Config)
	for _, field := range meta.Fields {
		if field.Secret && config[field.Key] == "" {
			config[field.Key] = existing.Config[field.Key]
		}
	}
	if message := validateAccountConfig(meta, config); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}

	if err := s.store.UpdateAccount(r.Context(), id, request.Name, strings.TrimSpace(request.Remark), config); err != nil {
		storeError(w, err)
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "account.update", "", request.Name, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, s.sanitizeAccount(account))
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.store.DeleteAccount(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "account.delete", "", account.Name, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) remoteDomains(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	provider, err := s.providerFor(account)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	remote, err := provider.ListDomains(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "获取域名失败: "+err.Error())
		return
	}
	existing, err := s.store.ListDomainNamesByAccount(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	sort.Slice(remote, func(i, j int) bool { return remote[i].Name < remote[j].Name })

	items := make([]map[string]any, 0, len(remote))
	for _, domain := range remote {
		items = append(items, map[string]any{
			"id":    domain.ID,
			"name":  domain.Name,
			"added": existing[domain.Name],
		})
	}
	writeJSON(w, http.StatusOK, items)
}
