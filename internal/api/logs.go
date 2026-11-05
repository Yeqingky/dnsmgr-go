package api

import (
	"net/http"

	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

func (s *Server) listLogs(w http.ResponseWriter, r *http.Request, user store.User) {
	page, size := pageParams(r)
	logs, total, err := s.store.ListLogs(r.Context(), user.ID, user.Role == store.RoleAdmin,
		r.URL.Query().Get("keyword"), page, size)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, paged(logs, total, page, size))
}
