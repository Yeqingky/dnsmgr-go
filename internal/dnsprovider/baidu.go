package dnsprovider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type baidu struct {
	baseURL   string
	endpoint  string
	accessKey string
	secretKey string
	client    *http.Client
}

func baiduMeta() Meta {
	return Meta{
		Type: "baidu",
		Name: "百度云 DNS",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "SecretAccessKey", Label: "Secret Access Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newBaidu(config map[string]string) (Provider, error) {
	accessKey := strings.TrimSpace(config["AccessKeyId"])
	secretKey := strings.TrimSpace(config["SecretAccessKey"])
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("baidu: AccessKeyId and SecretAccessKey are required")
	}
	endpoint := "dns.baidubce.com"
	return &baidu{
		baseURL:   "https://" + endpoint,
		endpoint:  endpoint,
		accessKey: accessKey,
		secretKey: secretKey,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func baiduCanonicalURI(path string) string {
	if path == "" {
		return "/"
	}
	encoded := strings.ReplaceAll(aliyunPercentEncode(path), "%2F", "/")
	if !strings.HasPrefix(encoded, "/") {
		encoded = "/" + encoded
	}
	return encoded
}

func baiduCanonicalQuery(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		if key == "authorization" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, aliyunPercentEncode(key)+"="+aliyunPercentEncode(values.Get(key)))
	}
	return strings.Join(parts, "&")
}

func baiduSignature(accessKey, secretKey, method, path string, query url.Values,
	headers map[string]string, timestamp time.Time) string {
	lowered := map[string]string{}
	for key, value := range headers {
		lowered[strings.ToLower(key)] = strings.TrimSpace(value)
	}
	keys := make([]string, 0, len(lowered))
	for key := range lowered {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	canonicalHeaders := make([]string, 0, len(keys))
	for _, key := range keys {
		canonicalHeaders = append(canonicalHeaders,
			aliyunPercentEncode(key)+":"+aliyunPercentEncode(lowered[key]))
	}
	signedHeaders := strings.Join(keys, ";")

	canonicalRequest := method + "\n" +
		baiduCanonicalURI(path) + "\n" +
		baiduCanonicalQuery(query) + "\n" +
		strings.Join(canonicalHeaders, "\n")

	date := timestamp.UTC().Format("2006-01-02T15:04:05Z")
	authString := "bce-auth-v1/" + accessKey + "/" + date + "/1800"
	signingKey := hmacSHA256([]byte(secretKey), authString)
	signature := hex.EncodeToString(hmacSHA256(signingKey, canonicalRequest))

	return authString + "/" + signedHeaders + "/" + signature
}

func (b *baidu) request(ctx context.Context, method, path string, query url.Values, payload map[string]any) (map[string]any, error) {
	var body string
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = string(raw)
	}
	now := time.Now().UTC()
	headers := map[string]string{
		"Host":       b.endpoint,
		"x-bce-date": now.Format("2006-01-02T15:04:05Z"),
	}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	authorization := baiduSignature(b.accessKey, b.secretKey, method, path, query, headers, now)

	target := b.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Host = b.endpoint
	for key, value := range headers {
		if key == "Host" {
			continue
		}
		req.Header.Set(key, value)
	}
	req.Header.Set("Authorization", authorization)

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("baidu: decode response: %w", err)
	}
	if message := asString(result["message"]); message != "" {
		return nil, fmt.Errorf("baidu: %s", message)
	}
	return result, nil
}

func (b *baidu) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	query := url.Values{"maxKeys": {"1000"}}
	for {
		data, err := b.request(ctx, http.MethodGet, "/v1/dns/zone", query, nil)
		if err != nil {
			return nil, err
		}
		for _, item := range asSlice(data["zones"]) {
			row := asMap(item)
			name := strings.TrimSuffix(asString(row["name"]), ".")
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["id"]), Name: name})
		}
		marker := asString(data["nextMarker"])
		if data["isTruncated"] != true || marker == "" {
			break
		}
		query.Set("marker", marker)
	}
	return domains, nil
}

func baiduFullName(name, domainName string) string {
	if name == "" || name == "@" {
		return domainName
	}
	return name + "." + domainName
}

func baiduRelativeName(name, domainName string) string {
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

func (b *baidu) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	query := url.Values{"maxKeys": {"1000"}}
	for {
		data, err := b.request(ctx, http.MethodGet, "/v1/dns/zone/"+domain.Name+"/record", query, nil)
		if err != nil {
			return nil, err
		}
		for _, item := range asSlice(data["records"]) {
			row := asMap(item)
			var priority *int
			if value := asInt(row["priority"]); value != 0 {
				priority = &value
			}
			records = append(records, Record{
				ID:       asString(row["id"]),
				Type:     asString(row["type"]),
				Name:     baiduFullName(asString(row["rr"]), domain.Name),
				Value:    asString(row["value"]),
				TTL:      asInt(row["ttl"]),
				Priority: priority,
				Comment:  asString(row["description"]),
			})
		}
		marker := asString(data["nextMarker"])
		if data["isTruncated"] != true || marker == "" {
			break
		}
		query.Set("marker", marker)
	}
	return records, nil
}

func baiduParams(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := map[string]any{
		"rr":          baiduRelativeName(input.Name, domain.Name),
		"type":        recordType,
		"value":       strings.TrimSpace(input.Value),
		"line":        "0",
		"ttl":         ttl,
		"description": input.Comment,
	}
	if recordType == "MX" && input.Priority != nil {
		params["priority"] = *input.Priority
	}
	return params
}

func baiduResult(id string, input RecordInput) Record {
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
		Comment:  input.Comment,
	}
}

func clientToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return hex.EncodeToString(buf)
}

func (b *baidu) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := b.request(ctx, http.MethodPost, "/v1/dns/zone/"+domain.Name+"/record",
		url.Values{"clientToken": {clientToken()}}, baiduParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	record := baiduResult(asString(data["id"]), input)
	if record.ID == "" {
		if records, listErr := b.ListRecords(ctx, domain); listErr == nil {
			name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
			recordType := strings.ToUpper(strings.TrimSpace(input.Type))
			value := strings.TrimSpace(input.Value)
			for _, item := range records {
				if strings.EqualFold(item.Name, name) && item.Type == recordType && item.Value == value {
					record.ID = item.ID
					break
				}
			}
		}
	}
	return record, nil
}

func (b *baidu) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	if _, err := b.request(ctx, http.MethodPut,
		"/v1/dns/zone/"+domain.Name+"/record/"+recordID,
		url.Values{"clientToken": {clientToken()}}, baiduParams(domain, input)); err != nil {
		return Record{}, err
	}
	return baiduResult(recordID, input), nil
}

func (b *baidu) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := b.request(ctx, http.MethodDelete,
		"/v1/dns/zone/"+domain.Name+"/record/"+recordID,
		url.Values{"clientToken": {clientToken()}}, nil)
	return err
}
