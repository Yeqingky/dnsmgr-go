package dnsprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var dnslaTypeNames = map[int]string{
	1:   "A",
	2:   "NS",
	5:   "CNAME",
	15:  "MX",
	16:  "TXT",
	28:  "AAAA",
	33:  "SRV",
	257: "CAA",
	256: "URL转发",
}

type dnsla struct {
	baseURL   string
	apiID     string
	apiSecret string
	client    *http.Client
}

func dnslaMeta() Meta {
	return Meta{
		Type: "dnsla",
		Name: "DNSLA",
		Fields: []Field{
			{Key: "apiid", Label: "API ID", Type: "text", Required: true},
			{Key: "apisecret", Label: "API Secret", Type: "password", Required: true, Secret: true},
		},
	}
}

func newDNSLA(config map[string]string) (Provider, error) {
	apiID := strings.TrimSpace(config["apiid"])
	apiSecret := strings.TrimSpace(config["apisecret"])
	if apiID == "" || apiSecret == "" {
		return nil, fmt.Errorf("dnsla: apiid and apisecret are required")
	}
	return &dnsla{
		baseURL:   "https://api.dns.la",
		apiID:     apiID,
		apiSecret: apiSecret,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (d *dnsla) request(ctx context.Context, method, path string, params map[string]any) (map[string]any, error) {
	query := url.Values{}
	var body string
	switch method {
	case http.MethodGet, http.MethodDelete:
		for key, value := range params {
			if value != nil {
				query.Set(key, fmt.Sprint(value))
			}
		}
	default:
		if params != nil {
			raw, err := json.Marshal(params)
			if err != nil {
				return nil, err
			}
			body = string(raw)
		}
	}

	target := d.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(d.apiID+":"+d.apiSecret)))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("dnsla: 返回数据解析失败")
	}
	if payload.Code != 200 {
		message := payload.Msg
		if message == "" {
			message = fmt.Sprintf("code %d", payload.Code)
		}
		return nil, fmt.Errorf("dnsla: %s", message)
	}
	if payload.Data == nil {
		payload.Data = map[string]any{}
	}
	return payload.Data, nil
}

func (d *dnsla) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := d.request(ctx, http.MethodGet, "/api/domainList", map[string]any{
			"pageIndex": page,
			"pageSize":  100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["results"])
		for _, item := range items {
			row := asMap(item)
			name := strings.TrimSuffix(asString(row["displayDomain"]), ".")
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["id"]), Name: name})
		}
		if len(items) < 100 || page*100 >= asInt(data["total"]) {
			break
		}
	}
	return domains, nil
}

func dnslaFullName(name, domainName string) string {
	if name == "" || name == "@" {
		return domainName
	}
	return name + "." + domainName
}

func dnslaRelativeName(name, domainName string) string {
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

func dnslaTypeName(id int, domaint bool) string {
	if id == 256 {
		if domaint {
			return "REDIRECT_URL"
		}
		return "FORWARD_URL"
	}
	if name, ok := dnslaTypeNames[id]; ok {
		return name
	}
	return strconv.Itoa(id)
}

func dnslaTypeID(name string) int {
	switch name {
	case "REDIRECT_URL", "FORWARD_URL":
		return 256
	}
	for id, typeName := range dnslaTypeNames {
		if typeName == name {
			return id
		}
	}
	return 0
}

func (d *dnsla) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		data, err := d.request(ctx, http.MethodGet, "/api/recordList", map[string]any{
			"domainId":  domain.ID,
			"pageIndex": page,
			"pageSize":  100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["results"])
		for _, item := range items {
			row := asMap(item)
			var priority *int
			if value := asInt(row["preference"]); value != 0 {
				priority = &value
			}
			records = append(records, Record{
				ID:       asString(row["id"]),
				Type:     dnslaTypeName(asInt(row["type"]), row["domaint"] == true),
				Name:     dnslaFullName(asString(row["host"]), domain.Name),
				Value:    asString(row["data"]),
				TTL:      asInt(row["ttl"]),
				Priority: priority,
			})
		}
		if len(items) < 100 || page*100 >= asInt(data["total"]) {
			break
		}
	}
	return records, nil
}

func dnslaParams(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	typeID := dnslaTypeID(recordType)
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := map[string]any{
		"domainId": domain.ID,
		"type":     typeID,
		"host":     dnslaRelativeName(input.Name, domain.Name),
		"data":     strings.TrimSpace(input.Value),
		"ttl":      ttl,
		"lineId":   "",
	}
	if recordType == "MX" && input.Priority != nil {
		params["preference"] = *input.Priority
	}
	if recordType == "REDIRECT_URL" {
		params["dominant"] = true
	}
	if recordType == "FORWARD_URL" {
		params["dominant"] = false
	}
	return params
}

func dnslaResult(id string, input RecordInput) Record {
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	return Record{
		ID:       id,
		Type:     strings.ToUpper(strings.TrimSpace(input.Type)),
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
	}
}

func (d *dnsla) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := d.request(ctx, http.MethodPost, "/api/record", dnslaParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	return dnslaResult(asString(data["id"]), input), nil
}

func (d *dnsla) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := dnslaParams(domain, input)
	delete(params, "domainId")
	params["id"] = recordID
	if _, err := d.request(ctx, http.MethodPut, "/api/record", params); err != nil {
		return Record{}, err
	}
	return dnslaResult(recordID, input), nil
}

func (d *dnsla) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := d.request(ctx, http.MethodDelete, "/api/record", map[string]any{"id": recordID})
	return err
}
