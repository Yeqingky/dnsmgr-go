package dnsprovider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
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

type huawei struct {
	baseURL   string
	endpoint  string
	accessKey string
	secretKey string
	client    *http.Client
}

func huaweiMeta() Meta {
	return Meta{
		Type: "huawei",
		Name: "华为云 DNS",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "SecretAccessKey", Label: "Secret Access Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newHuawei(config map[string]string) (Provider, error) {
	accessKey := strings.TrimSpace(config["AccessKeyId"])
	secretKey := strings.TrimSpace(config["SecretAccessKey"])
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("huawei: AccessKeyId and SecretAccessKey are required")
	}
	endpoint := "dns.myhuaweicloud.com"
	return &huawei{
		baseURL:   "https://" + endpoint,
		endpoint:  endpoint,
		accessKey: accessKey,
		secretKey: secretKey,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func huaweiCanonicalURI(path string) string {
	if path == "" {
		return "/"
	}
	parts := strings.Split(path, "/")
	for index, part := range parts {
		parts[index] = aliyunPercentEncode(part)
	}
	result := strings.Join(parts, "/")
	if !strings.HasSuffix(result, "/") {
		result += "/"
	}
	return result
}

func huaweiCanonicalQuery(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, aliyunPercentEncode(key)+"="+aliyunPercentEncode(query.Get(key)))
	}
	return strings.Join(parts, "&")
}

func huaweiSignature(accessKey, secretKey, method, path string, query url.Values,
	headers map[string]string, body string) string {
	lowered := map[string]string{}
	for key, value := range headers {
		lowered[strings.ToLower(key)] = strings.TrimSpace(value)
	}
	keys := make([]string, 0, len(lowered))
	for key := range lowered {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var canonicalHeaders strings.Builder
	for _, key := range keys {
		canonicalHeaders.WriteString(key)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(lowered[key])
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	canonicalRequest := method + "\n" +
		huaweiCanonicalURI(path) + "\n" +
		huaweiCanonicalQuery(query) + "\n" +
		canonicalHeaders.String() + "\n" +
		signedHeaders + "\n" +
		sha256Hex([]byte(body))

	date := lowered["x-sdk-date"]
	stringToSign := "SDK-HMAC-SHA256\n" + date + "\n" + sha256Hex([]byte(canonicalRequest))
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(stringToSign))

	return "SDK-HMAC-SHA256 Access=" + accessKey +
		", SignedHeaders=" + signedHeaders +
		", Signature=" + hex.EncodeToString(mac.Sum(nil))
}

func (h *huawei) request(ctx context.Context, method, path string, query url.Values, payload map[string]any) (map[string]any, error) {
	var body string
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = string(raw)
	}

	headers := map[string]string{
		"Host":       h.endpoint,
		"X-Sdk-Date": time.Now().UTC().Format("20060102T150405Z"),
	}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	signature := huaweiSignature(h.accessKey, h.secretKey, method, path, query, headers, body)

	target := h.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Host = h.endpoint
	for key, value := range headers {
		if key == "Host" {
			continue
		}
		req.Header.Set(key, value)
	}
	req.Header.Set("Authorization", signature)

	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("huawei: decode response: %w", err)
	}
	if apiError := asMap(result["error"]); apiError != nil {
		if message := asString(apiError["error_msg"]); message != "" {
			return nil, fmt.Errorf("huawei: %s", message)
		}
	}
	if message := asString(result["error_msg"]); message != "" {
		return nil, fmt.Errorf("huawei: %s", message)
	}
	if message := asString(result["message"]); message != "" {
		return nil, fmt.Errorf("huawei: %s", message)
	}
	return result, nil
}

func (h *huawei) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for offset := 0; ; offset += 100 {
		data, err := h.request(ctx, http.MethodGet, "/v2/zones", url.Values{
			"offset": {strconv.Itoa(offset)},
			"limit":  {"100"},
		}, nil)
		if err != nil {
			return nil, err
		}
		items := asSlice(data["zones"])
		for _, item := range items {
			row := asMap(item)
			name := strings.TrimSuffix(asString(row["name"]), ".")
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["id"]), Name: name})
		}
		total := asInt(asMap(data["metadata"])["total_count"])
		if len(items) < 100 || offset+len(items) >= total {
			break
		}
	}
	return domains, nil
}

func huaweiRecordsValue(value any) string {
	items := asSlice(value)
	if len(items) == 0 {
		return asString(value)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, asString(item))
	}
	return strings.Join(parts, ",")
}

func (h *huawei) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for offset := 0; ; offset += 100 {
		data, err := h.request(ctx, http.MethodGet, "/v2.1/zones/"+domain.ID+"/recordsets", url.Values{
			"offset": {strconv.Itoa(offset)},
			"limit":  {"100"},
		}, nil)
		if err != nil {
			return nil, err
		}
		items := asSlice(data["recordsets"])
		for _, item := range items {
			row := asMap(item)
			zoneName := asString(row["zone_name"])
			if zoneName == "" {
				zoneName = domain.Name
			}
			var priority *int
			if value := asInt(row["mx"]); value != 0 {
				priority = &value
			}
			name := strings.TrimSuffix(asString(row["name"]), ".")
			if name == "" {
				name = zoneName
			}
			records = append(records, Record{
				ID:       asString(row["id"]),
				Type:     asString(row["type"]),
				Name:     name,
				Value:    huaweiRecordsValue(row["records"]),
				TTL:      asInt(row["ttl"]),
				Priority: priority,
				Comment:  asString(row["description"]),
			})
		}
		total := asInt(asMap(data["metadata"])["total_count"])
		if len(items) < 100 || offset+len(items) >= total {
			break
		}
	}
	return records, nil
}

func huaweiFullName(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || name == "@" {
		return domainName + "."
	}
	return name + "."
}

func huaweiParams(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	if recordType == "TXT" && !strings.HasPrefix(value, `"`) {
		value = `"` + value + `"`
	}
	parts := strings.Split(value, ",")
	for left, right := 0, len(parts)-1; left < right; left, right = left+1, right-1 {
		parts[left], parts[right] = parts[right], parts[left]
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	return map[string]any{
		"name":        huaweiFullName(input.Name, domain.Name),
		"type":        recordType,
		"records":     parts,
		"line":        "0",
		"ttl":         ttl,
		"description": input.Comment,
	}
}

func huaweiResult(id string, input RecordInput) Record {
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	return Record{
		ID:      id,
		Type:    strings.ToUpper(strings.TrimSpace(input.Type)),
		Name:    strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:   strings.TrimSpace(input.Value),
		TTL:     ttl,
		Comment: input.Comment,
	}
}

func (h *huawei) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := h.request(ctx, http.MethodPost, "/v2.1/zones/"+domain.ID+"/recordsets", nil, huaweiParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	return huaweiResult(asString(data["id"]), input), nil
}

func (h *huawei) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	if _, err := h.request(ctx, http.MethodPut,
		"/v2.1/zones/"+domain.ID+"/recordsets/"+recordID, nil, huaweiParams(domain, input)); err != nil {
		return Record{}, err
	}
	return huaweiResult(recordID, input), nil
}

func (h *huawei) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := h.request(ctx, http.MethodDelete,
		"/v2.1/zones/"+domain.ID+"/recordsets/"+recordID, nil, nil)
	return err
}
