package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Yeqingky/dnsmgr-go/internal/auth"
	"github.com/Yeqingky/dnsmgr-go/internal/dnsprovider"
	"github.com/Yeqingky/dnsmgr-go/internal/store"
)

var (
	errDomainNotFound  = errors.New("domain not found")
	errDomainForbidden = errors.New("domain forbidden")
	errProviderConfig  = errors.New("provider config invalid")
)

func (s *Server) domainAccess(ctx context.Context, user store.User, domainID int64) (store.Domain, dnsprovider.Provider, store.AccessScope, error) {
	domain, err := s.store.GetDomain(ctx, domainID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Domain{}, nil, store.AccessScope{}, errDomainNotFound
		}
		return store.Domain{}, nil, store.AccessScope{}, err
	}
	scope, err := s.store.DomainScope(ctx, user, domain.Name)
	if err != nil {
		return store.Domain{}, nil, store.AccessScope{}, err
	}
	if !scope.Allowed {
		return store.Domain{}, nil, store.AccessScope{}, errDomainForbidden
	}
	account, err := s.store.GetAccount(ctx, domain.AccountID)
	if err != nil {
		return store.Domain{}, nil, store.AccessScope{}, err
	}
	provider, err := s.providerFor(account)
	if err != nil {
		return store.Domain{}, nil, store.AccessScope{}, fmt.Errorf("%w: %v", errProviderConfig, err)
	}
	return domain, provider, scope, nil
}

func writeDomainAccessError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errDomainNotFound):
		writeError(w, http.StatusNotFound, "域名不存在")
	case errors.Is(err, errDomainForbidden):
		writeError(w, http.StatusForbidden, "没有该域名的权限")
	case errors.Is(err, errProviderConfig):
		writeError(w, http.StatusBadRequest, "平台账号配置错误: "+err.Error())
	default:
		storeError(w, err)
	}
}

// inScope reports whether a record name is covered by a permission scope.
// An empty sub means the whole domain; otherwise sub is a subdomain prefix
// such as "www" or "a.b".
func inScope(recordName, domainName, sub string) bool {
	if sub == "" {
		return true
	}
	if recordName == sub {
		return true
	}
	return recordName == sub+"."+domainName ||
		strings.HasSuffix(recordName, "."+sub+"."+domainName)
}

func filterRecords(records []dnsprovider.Record, domainName, sub string) []dnsprovider.Record {
	if sub == "" {
		return records
	}
	filtered := make([]dnsprovider.Record, 0, len(records))
	for _, record := range records {
		if inScope(record.Name, domainName, sub) {
			filtered = append(filtered, record)
		}
	}
	return filtered
}

func (s *Server) listRecords(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	domain, provider, scope, err := s.domainAccess(r.Context(), user, id)
	if err != nil {
		writeDomainAccessError(w, err)
		return
	}
	records, err := provider.ListRecords(r.Context(), dnsprovider.RemoteDomain{ID: domain.RemoteID, Name: domain.Name})
	if err != nil {
		writeError(w, http.StatusBadGateway, "获取解析记录失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterRecords(records, domain.Name, scope.Sub))
}

type recordRequest struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	TTL      int    `json:"ttl"`
	Proxied  bool   `json:"proxied"`
	Priority *int   `json:"priority"`
	Comment  string `json:"comment"`
}

func (request recordRequest) input() dnsprovider.RecordInput {
	return dnsprovider.RecordInput{
		Type:     strings.ToUpper(strings.TrimSpace(request.Type)),
		Name:     strings.TrimSpace(request.Name),
		Value:    strings.TrimSpace(request.Value),
		TTL:      request.TTL,
		Proxied:  request.Proxied,
		Priority: request.Priority,
		Comment:  strings.TrimSpace(request.Comment),
	}
}

func validateRecordInput(input dnsprovider.RecordInput, domainName, sub string) string {
	switch {
	case input.Type == "":
		return "记录类型不能为空"
	case input.Name == "":
		return "记录名不能为空"
	case input.Value == "":
		return "记录值不能为空"
	}
	if input.Name != domainName && !strings.HasSuffix(input.Name, "."+domainName) {
		return "记录名必须属于域名 " + domainName
	}
	if !inScope(input.Name, domainName, sub) {
		return "没有该记录名的权限"
	}
	return ""
}

func (s *Server) createRecord(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	domain, provider, scope, err := s.domainAccess(r.Context(), user, id)
	if err != nil {
		writeDomainAccessError(w, err)
		return
	}
	var request recordRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	input := request.input()
	if message := validateRecordInput(input, domain.Name, scope.Sub); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}

	record, err := provider.CreateRecord(r.Context(), dnsprovider.RemoteDomain{ID: domain.RemoteID, Name: domain.Name}, input)
	if err != nil {
		writeError(w, http.StatusBadGateway, "创建解析失败: "+err.Error())
		return
	}
	s.store.AddLog(r.Context(), user, "record.create", domain.Name,
		fmt.Sprintf("%s %s %s", record.Type, record.Name, record.Value), auth.ClientIP(r))
	writeJSON(w, http.StatusCreated, record)
}

func (s *Server) updateRecord(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	recordID := strings.TrimSpace(r.PathValue("rid"))
	if recordID == "" {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	domain, provider, scope, err := s.domainAccess(r.Context(), user, id)
	if err != nil {
		writeDomainAccessError(w, err)
		return
	}
	var request recordRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	input := request.input()
	if message := validateRecordInput(input, domain.Name, scope.Sub); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}

	remote := dnsprovider.RemoteDomain{ID: domain.RemoteID, Name: domain.Name}
	existing, err := provider.ListRecords(r.Context(), remote)
	if err != nil {
		writeError(w, http.StatusBadGateway, "获取解析记录失败: "+err.Error())
		return
	}
	found := false
	for _, record := range existing {
		if record.ID == recordID {
			if !inScope(record.Name, domain.Name, scope.Sub) {
				writeError(w, http.StatusForbidden, "没有该记录的权限")
				return
			}
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "记录不存在")
		return
	}

	record, err := provider.UpdateRecord(r.Context(), remote, recordID, input)
	if err != nil {
		writeError(w, http.StatusBadGateway, "更新解析失败: "+err.Error())
		return
	}
	s.store.AddLog(r.Context(), user, "record.update", domain.Name,
		fmt.Sprintf("%s %s %s", record.Type, record.Name, record.Value), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) deleteRecord(w http.ResponseWriter, r *http.Request, user store.User) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	recordID := strings.TrimSpace(r.PathValue("rid"))
	if recordID == "" {
		writeError(w, http.StatusBadRequest, "参数错误")
		return
	}
	domain, provider, scope, err := s.domainAccess(r.Context(), user, id)
	if err != nil {
		writeDomainAccessError(w, err)
		return
	}

	remote := dnsprovider.RemoteDomain{ID: domain.RemoteID, Name: domain.Name}
	records, err := provider.ListRecords(r.Context(), remote)
	if err != nil {
		writeError(w, http.StatusBadGateway, "获取解析记录失败: "+err.Error())
		return
	}
	var target *dnsprovider.Record
	for index := range records {
		if records[index].ID == recordID {
			target = &records[index]
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, "记录不存在")
		return
	}
	if !inScope(target.Name, domain.Name, scope.Sub) {
		writeError(w, http.StatusForbidden, "没有该记录的权限")
		return
	}
	if err := provider.DeleteRecord(r.Context(), remote, recordID); err != nil {
		writeError(w, http.StatusBadGateway, "删除解析失败: "+err.Error())
		return
	}
	s.store.AddLog(r.Context(), user, "record.delete", domain.Name,
		fmt.Sprintf("%s %s %s", target.Type, target.Name, target.Value), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
