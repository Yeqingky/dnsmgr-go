package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type goedge struct {
	baseURL     string
	accessKeyID string
	accessKey   string
	userType    string
	nsClusterID int
	userID      int
	accessToken string
	client      *http.Client
}

func goedgeMeta() Meta {
	return Meta{
		Type: "goedge",
		Name: "GoEdge",
		Fields: []Field{
			{Key: "base_url", Label: "API 地址", Type: "text", Placeholder: "https://goedge.example.com", Required: true},
			{Key: "accessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "accessKey", Label: "AccessKey", Type: "password", Required: true, Secret: true},
			{Key: "nsClusterId", Label: "DNS 集群 ID", Type: "text", Required: true},
			{Key: "type", Label: "密钥类型", Type: "text", Placeholder: "admin 或 user", Help: "留空使用 admin"},
			{Key: "userId", Label: "用户 ID", Type: "text", Help: "admin 类型可指定用户，留空表示全部"},
		},
	}
}

func newGoEdge(config map[string]string) (Provider, error) {
	baseURL := strings.TrimSuffix(strings.TrimSpace(config["base_url"]), "/")
	accessKeyID := strings.TrimSpace(config["accessKeyId"])
	accessKey := strings.TrimSpace(config["accessKey"])
	clusterID, err := strconv.Atoi(strings.TrimSpace(config["nsClusterId"]))
	if baseURL == "" || accessKeyID == "" || accessKey == "" || err != nil || clusterID <= 0 {
		return nil, fmt.Errorf("goedge: base_url, accessKeyId, accessKey and nsClusterId are required")
	}
	userType := strings.ToLower(strings.TrimSpace(config["type"]))
	if userType == "" {
		userType = "admin"
	}
	userID, _ := strconv.Atoi(strings.TrimSpace(config["userId"]))
	return &goedge{
		baseURL:     baseURL,
		accessKeyID: accessKeyID,
		accessKey:   accessKey,
		userType:    userType,
		nsClusterID: clusterID,
		userID:      userID,
		client:      &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (g *goedge) ensureToken(ctx context.Context) error {
	if g.accessToken != "" {
		return nil
	}
	status, data, err := sendRequest(ctx, g.client, http.MethodPost,
		g.baseURL+"/APIAccessTokenService/getAPIAccessToken", nil,
		map[string]any{
			"type":        g.userType,
			"accessKeyId": g.accessKeyID,
			"accessKey":   g.accessKey,
		})
	if err != nil {
		return err
	}
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || status != http.StatusOK ||
		payload.Code != http.StatusOK || payload.Data.Token == "" {
		message := payload.Message
		if message == "" {
			message = "获取 AccessToken 失败"
		}
		return fmt.Errorf("goedge: %s", message)
	}
	g.accessToken = payload.Data.Token
	return nil
}

func (g *goedge) request(ctx context.Context, path string, body any) (map[string]any, error) {
	if err := g.ensureToken(ctx); err != nil {
		return nil, err
	}
	status, data, err := sendRequest(ctx, g.client, http.MethodPost, g.baseURL+path,
		map[string]string{"X-Edge-Access-Token": g.accessToken}, body)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("goedge: decode response: %w", err)
	}
	if status != http.StatusOK || payload.Code != http.StatusOK {
		if payload.Message != "" {
			return nil, fmt.Errorf("goedge: %s", payload.Message)
		}
		return nil, fmt.Errorf("goedge: request failed with status %d", status)
	}
	if payload.Data == nil {
		payload.Data = map[string]any{}
	}
	return payload.Data, nil
}

func (g *goedge) withUser(payload map[string]any) map[string]any {
	if g.userType == "admin" && g.userID > 0 {
		payload["userId"] = g.userID
	}
	return payload
}

func (g *goedge) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for offset := 0; ; offset += 100 {
		payload := g.withUser(map[string]any{
			"nsClusterId": g.nsClusterID,
			"offset":      offset,
			"size":        100,
		})
		data, err := g.request(ctx, "/NSDomainService/listNSDomains", payload)
		if err != nil {
			return nil, err
		}
		items, _ := data["nsDomains"].([]any)
		for _, item := range items {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := row["name"].(string)
			id := row["id"]
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: fmt.Sprint(id), Name: name})
		}
		if len(items) < 100 {
			break
		}
	}
	return domains, nil
}

func goedgeFullName(name, domainName string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "@" || strings.EqualFold(name, domainName) {
		return domainName
	}
	if strings.HasSuffix(strings.ToLower(name), "."+strings.ToLower(domainName)) {
		return strings.TrimSuffix(name, ".")
	}
	return name + "." + domainName
}

func goedgeRelativeName(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || strings.EqualFold(name, domainName) {
		return "@"
	}
	suffix := "." + domainName
	if strings.HasSuffix(strings.ToLower(name), strings.ToLower(suffix)) {
		return name[:len(name)-len(suffix)]
	}
	return name
}

func goedgePriority(row map[string]any) *int {
	value, err := strconv.Atoi(fmt.Sprint(row["mxPriority"]))
	if err != nil || value == 0 {
		return nil
	}
	return &value
}

func (g *goedge) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	domainID, err := strconv.Atoi(domain.ID)
	if err != nil {
		return nil, fmt.Errorf("goedge: invalid domain id")
	}
	records := []Record{}
	for offset := 0; ; offset += 100 {
		data, err := g.request(ctx, "/NSRecordService/listNSRecords", map[string]any{
			"nsDomainId": domainID,
			"offset":     offset,
			"size":       100,
		})
		if err != nil {
			return nil, err
		}
		items, _ := data["nsRecords"].([]any)
		for _, item := range items {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := row["name"].(string)
			recordType, _ := row["type"].(string)
			value, _ := row["value"].(string)
			description, _ := row["description"].(string)
			ttl, _ := strconv.Atoi(fmt.Sprint(row["ttl"]))
			records = append(records, Record{
				ID:       fmt.Sprint(row["id"]),
				Type:     strings.ToUpper(recordType),
				Name:     goedgeFullName(name, domain.Name),
				Value:    value,
				TTL:      ttl,
				Priority: goedgePriority(row),
				Comment:  description,
			})
		}
		if len(items) < 100 {
			break
		}
	}
	return records, nil
}

func (g *goedge) recordPayload(domain RemoteDomain, input RecordInput) (map[string]any, error) {
	domainID, err := strconv.Atoi(domain.ID)
	if err != nil {
		return nil, fmt.Errorf("goedge: invalid domain id")
	}
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	mx := 0
	if recordType == "MX" && input.Priority != nil {
		mx = *input.Priority
	}
	return map[string]any{
		"nsDomainId":   domainID,
		"name":         goedgeRelativeName(input.Name, domain.Name),
		"type":         recordType,
		"value":        strings.TrimSpace(input.Value),
		"ttl":          ttl,
		"nsRouteCodes": []string{"default"},
		"weight":       0,
		"mxPriority":   mx,
		"description":  input.Comment,
	}, nil
}

func goedgeResult(recordID string, input RecordInput) Record {
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	return Record{
		ID:       recordID,
		Type:     strings.ToUpper(strings.TrimSpace(input.Type)),
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
		Comment:  input.Comment,
	}
}

func (g *goedge) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	payload, err := g.recordPayload(domain, input)
	if err != nil {
		return Record{}, err
	}
	data, err := g.request(ctx, "/NSRecordService/createNSRecord", payload)
	if err != nil {
		return Record{}, err
	}
	return goedgeResult(fmt.Sprint(data["nsRecordId"]), input), nil
}

func (g *goedge) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	id, err := strconv.Atoi(recordID)
	if err != nil {
		return Record{}, fmt.Errorf("goedge: invalid record id")
	}
	payload, err := g.recordPayload(domain, input)
	if err != nil {
		return Record{}, err
	}
	payload["nsRecordId"] = id
	payload["isOn"] = true

	current, err := g.request(ctx, "/NSRecordService/findNSRecord", map[string]any{"nsRecordId": id})
	if err == nil {
		if record, ok := current["nsRecord"].(map[string]any); ok {
			if isOn, ok := record["isOn"].(bool); ok {
				payload["isOn"] = isOn
			}
			if weight, ok := record["weight"]; ok {
				payload["weight"] = weight
			}
		}
	}
	if _, err := g.request(ctx, "/NSRecordService/updateNSRecord", payload); err != nil {
		return Record{}, err
	}
	return goedgeResult(recordID, input), nil
}

func (g *goedge) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	id, err := strconv.Atoi(recordID)
	if err != nil {
		return fmt.Errorf("goedge: invalid record id")
	}
	_, err = g.request(ctx, "/NSRecordService/deleteNSRecord", map[string]any{"nsRecordId": id})
	return err
}
