package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type namesilo struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func namesiloMeta() Meta {
	return Meta{
		Type: "namesilo",
		Name: "NameSilo",
		Fields: []Field{
			{Key: "api_key", Label: "API Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newNamesilo(config map[string]string) (Provider, error) {
	apiKey := strings.TrimSpace(config["api_key"])
	if apiKey == "" {
		return nil, fmt.Errorf("namesilo: api_key is required")
	}
	return &namesilo{
		baseURL: "https://www.namesilo.com/api/",
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (n *namesilo) request(ctx context.Context, operation string, params url.Values) (map[string]any, error) {
	query := url.Values{
		"version": {"1"},
		"type":    {"json"},
		"key":     {n.apiKey},
	}
	for key, values := range params {
		for _, value := range values {
			query.Add(key, value)
		}
	}
	status, data, err := sendRequest(ctx, n.client, http.MethodGet, n.baseURL+operation+"?"+query.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Reply map[string]any `json:"reply"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, fmt.Errorf("namesilo: 返回数据解析失败")
		}
		return nil, fmt.Errorf("namesilo: HTTP %d", status)
	}
	reply := payload.Reply
	if reply == nil {
		return nil, fmt.Errorf("namesilo: 返回数据解析失败")
	}
	code := asInt(reply["code"])
	if code != 300 {
		message := asString(reply["detail"])
		if message == "" {
			message = "未知错误"
		}
		return nil, fmt.Errorf("namesilo: %s", message)
	}
	return reply, nil
}

func (n *namesilo) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		reply, err := n.request(ctx, "listDomains", url.Values{
			"page":     {strconv.Itoa(page)},
			"pageSize": {"100"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(reply["domains"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["domain"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: name, Name: name})
		}
		total := asInt(asMap(reply["pager"])["total"])
		if len(items) < 100 || page*100 >= total {
			break
		}
	}
	return domains, nil
}

func namesiloFullName(host, domainName string) string {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" || host == "@" || strings.EqualFold(host, domainName) {
		return domainName
	}
	if strings.HasSuffix(strings.ToLower(host), "."+strings.ToLower(domainName)) {
		return host
	}
	return host + "." + domainName
}

func namesiloHost(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || name == "@" || strings.EqualFold(name, domainName) {
		return ""
	}
	suffix := "." + domainName
	if strings.HasSuffix(strings.ToLower(name), strings.ToLower(suffix)) {
		return name[:len(name)-len(suffix)]
	}
	return name
}

func (n *namesilo) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	reply, err := n.request(ctx, "dnsListRecords", url.Values{"domain": {domain.Name}})
	if err != nil {
		return nil, err
	}
	records := []Record{}
	items := asSlice(reply["resource_record"])
	if items == nil {
		if single := asMap(reply["resource_record"]); single != nil {
			items = []any{single}
		}
	}
	for _, item := range items {
		row := asMap(item)
		var priority *int
		if value := asInt(row["distance"]); value != 0 {
			priority = &value
		}
		records = append(records, Record{
			ID:       asString(row["record_id"]),
			Type:     asString(row["type"]),
			Name:     namesiloFullName(asString(row["host"]), domain.Name),
			Value:    asString(row["value"]),
			TTL:      asInt(row["ttl"]),
			Priority: priority,
		})
	}
	return records, nil
}

func namesiloParams(domain RemoteDomain, input RecordInput) url.Values {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := url.Values{
		"domain":  {domain.Name},
		"rrtype":  {recordType},
		"rrhost":  {namesiloHost(input.Name, domain.Name)},
		"rrvalue": {strings.TrimSpace(input.Value)},
		"rrttl":   {strconv.Itoa(ttl)},
	}
	if recordType == "MX" && input.Priority != nil {
		params.Set("rrdistance", strconv.Itoa(*input.Priority))
	}
	return params
}

func namesiloResult(id string, input RecordInput) Record {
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

func (n *namesilo) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	reply, err := n.request(ctx, "dnsAddRecord", namesiloParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	return namesiloResult(asString(reply["record_id"]), input), nil
}

func (n *namesilo) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := namesiloParams(domain, input)
	params.Set("rrid", recordID)
	if _, err := n.request(ctx, "dnsUpdateRecord", params); err != nil {
		return Record{}, err
	}
	return namesiloResult(recordID, input), nil
}

func (n *namesilo) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := n.request(ctx, "dnsDeleteRecord", url.Values{
		"domain": {domain.Name},
		"rrid":   {recordID},
	})
	return err
}
