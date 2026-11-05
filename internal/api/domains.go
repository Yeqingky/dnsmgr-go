package api

import (
	"net/http"
	"strings"

	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request, user store.User) {
	page, size := pageParams(r)
	domains, total, err := s.store.ListDomains(r.Context(), user.ID, user.Role == store.RoleAdmin,
		r.URL.Query().Get("keyword"), page, size)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, paged(domains, total, page, size))
}

func (s *Server) domainOptions(w http.ResponseWriter, r *http.Request, user store.User) {
	domains, err := s.store.ListAllDomains(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	options := make([]map[string]any, 0, len(domains))
	for _, domain := range domains {
		options = append(options, map[string]any{
			"id":           domain.ID,
			"name":         domain.Name,
			"account_name": domain.AccountName,
		})
	}
	writeJSON(w, http.StatusOK, options)
}

type domainResponse struct {
	store.Domain
	AccessSub string `json:"access_sub"`
}

func (s *Server) getDomain(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	domain, err := s.store.GetDomain(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	scope, err := s.store.DomainScope(r.Context(), user, domain.Name)
	if err != nil {
		storeError(w, err)
		return
	}
	if !scope.Allowed {
		writeError(w, http.StatusForbidden, "没有该域名的权限")
		return
	}
	writeJSON(w, http.StatusOK, domainResponse{Domain: domain, AccessSub: scope.Sub})
}

func (s *Server) createDomain(w http.ResponseWriter, r *http.Request, user store.User) {
	var request struct {
		AccountID int64  `json:"account_id"`
		Name      string `json:"name"`
		RemoteID  string `json:"remote_id"`
		Remark    string `json:"remark"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	request.Name = strings.ToLower(strings.TrimSpace(request.Name))
	request.RemoteID = strings.TrimSpace(request.RemoteID)
	request.Remark = strings.TrimSpace(request.Remark)
	if request.Name == "" || request.RemoteID == "" {
		writeError(w, http.StatusBadRequest, "域名信息不完整")
		return
	}
	if _, err := s.store.GetAccount(r.Context(), request.AccountID); err != nil {
		storeError(w, err)
		return
	}

	domain, err := s.store.CreateDomain(r.Context(), request.AccountID, request.Name, request.RemoteID, request.Remark)
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusBadRequest, "该域名已添加")
			return
		}
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "domain.create", domain.Name, "", auth.ClientIP(r))

	full, err := s.store.GetDomain(r.Context(), domain.ID)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, full)
}

func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	domain, err := s.store.GetDomain(r.Context(), id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.store.DeleteDomain(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	s.store.AddLog(r.Context(), user, "domain.delete", domain.Name, "", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
