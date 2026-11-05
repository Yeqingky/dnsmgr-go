package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Yeqingky/dnsmgr-go/internal/clientip"
	"github.com/Yeqingky/dnsmgr-go/internal/settings"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request, user store.User) {
	writeJSON(w, http.StatusOK, s.settings.All())
}

func (s *Server) clientIPSources(w http.ResponseWriter, r *http.Request, user store.User) {
	writeJSON(w, http.StatusOK, clientip.Candidates(r))
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request, user store.User) {
	var request struct {
		SiteName       *string `json:"site_name"`
		SessionTTLDays *string `json:"session_ttl_days"`
		SecureCookie   *string `json:"secure_cookie"`
		ClientIPSource *string `json:"client_ip_source"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}

	updates := map[string]string{}
	if request.SiteName != nil {
		siteName := strings.TrimSpace(*request.SiteName)
		if siteName == "" || len([]rune(siteName)) > 50 {
			writeError(w, http.StatusBadRequest, "站点名称需为 1-50 个字符")
			return
		}
		updates[settings.SiteName] = siteName
	}
	if request.SessionTTLDays != nil {
		days, err := strconv.Atoi(strings.TrimSpace(*request.SessionTTLDays))
		if err != nil || days < 1 || days > 365 {
			writeError(w, http.StatusBadRequest, "会话有效期需为 1-365 天")
			return
		}
		updates[settings.SessionTTLDays] = strconv.Itoa(days)
	}
	if request.SecureCookie != nil {
		value := strings.TrimSpace(*request.SecureCookie)
		if value != "true" && value != "false" {
			writeError(w, http.StatusBadRequest, "Secure Cookie 取值不正确")
			return
		}
		updates[settings.SecureCookie] = value
	}
	if request.ClientIPSource != nil {
		source := clientip.NormalizeSource(*request.ClientIPSource)
		if !clientip.ValidSource(source) {
			writeError(w, http.StatusBadRequest, "客户端 IP 获取方式不正确")
			return
		}
		updates[settings.ClientIPSource] = source
	}

	for key, value := range updates {
		if err := s.settings.Set(r.Context(), key, value); err != nil {
			storeError(w, err)
			return
		}
	}
	s.store.AddLog(r.Context(), user, "settings.update", "", strings.Join(keys(updates), ","), s.clientIP(r))
	writeJSON(w, http.StatusOK, s.settings.All())
}

func keys(values map[string]string) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	return result
}
