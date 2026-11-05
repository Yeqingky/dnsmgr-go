package api

import (
	"net/http"

	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, user store.User) {
	admin := user.Role == store.RoleAdmin

	domains, err := s.store.CountDomains(r.Context(), user.ID, admin)
	if err != nil {
		storeError(w, err)
		return
	}
	logs, err := s.store.CountLogsToday(r.Context(), user.ID, admin)
	if err != nil {
		storeError(w, err)
		return
	}

	payload := map[string]any{
		"role":       user.Role,
		"domains":    domains,
		"accounts":   0,
		"users":      0,
		"logs_today": logs,
	}
	if admin {
		accounts, err := s.store.CountAccounts(r.Context())
		if err != nil {
			storeError(w, err)
			return
		}
		users, err := s.store.CountUsers(r.Context())
		if err != nil {
			storeError(w, err)
			return
		}
		payload["accounts"] = accounts
		payload["users"] = users
	}
	writeJSON(w, http.StatusOK, payload)
}
