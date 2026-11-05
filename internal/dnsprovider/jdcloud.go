package dnsprovider

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type jdcloud struct {
	baseURL   string
	endpoint  string
	accessKey string
	secretKey string
	service   string
	region    string
	client    *http.Client
}

func jdcloudMeta() Meta {
	return Meta{
		Type: "jdcloud",
		Name: "京东云 DNS",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "AccessKeySecret", Label: "AccessKey Secret", Type: "password", Required: true, Secret: true},
			{Key: "region", Label: "地域", Type: "text", Placeholder: "cn-north-1", Help: "留空使用 cn-north-1"},
		},
	}
}

func newJDCloud(config map[string]string) (Provider, error) {
	accessKey := strings.TrimSpace(config["AccessKeyId"])
	secretKey := strings.TrimSpace(config["AccessKeySecret"])
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("jdcloud: AccessKeyId and AccessKeySecret are required")
	}
	region := strings.TrimSpace(config["region"])
	if region == "" {
		region = "cn-north-1"
	}
	endpoint := "domainservice.jdcloud-api.com"
	return &jdcloud{
		baseURL:   "https://" + endpoint,
		endpoint:  endpoint,
		accessKey: accessKey,
		secretKey: secretKey,
		service:   "domainservice",
		region:    region,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func jdcloudSignature(accessKey, secretKey, service, region, method, path string,
	query url.Values, headers map[string]string, body, date string) string {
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

	canonicalRequest := method + "\n" + path + "\n" +
		baiduCanonicalQuery(query) + "\n" +
		canonicalHeaders.String() + "\n" +
		signedHeaders + "\n" +
		sha256Hex([]byte(body))

	shortDate := date[:8]
	scope := shortDate + "/" + region + "/" + service + "/jdcloud2_request"
	stringToSign := "JDCLOUD2-HMAC-SHA256\n" + date + "\n" + scope + "\n" +
		sha256Hex([]byte(canonicalRequest))

	kDate := hmacSHA256([]byte("JDCLOUD2"+secretKey), shortDate)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "jdcloud2_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	return "JDCLOUD2-HMAC-SHA256 Credential=" + accessKey + "/" + scope +
		", SignedHeaders=" + signedHeaders +
		", Signature=" + signature
}

func (j *jdcloud) request(ctx context.Context, method, action string, params map[string]any) (map[string]any, error) {
	path := "/v2/regions/" + j.region + action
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

	date := time.Now().UTC().Format("20060102T150405Z")
	headers := map[string]string{
		"Host":                j.endpoint,
		"x-jdcloud-algorithm": "JDCLOUD2-HMAC-SHA256",
		"x-jdcloud-date":      date,
		"x-jdcloud-nonce":     clientToken(),
	}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	authorization := jdcloudSignature(j.accessKey, j.secretKey, j.service, j.region,
		method, path, query, headers, body, date)

	target := j.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Host = j.endpoint
	for key, value := range headers {
		if key == "Host" {
			continue
		}
		req.Header.Set(key, value)
	}
	req.Header.Set("Authorization", authorization)

	resp, err := j.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("jdcloud: decode response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		if apiError := asMap(payload["error"]); apiError != nil {
			if message := asString(apiError["message"]); message != "" {
				return nil, fmt.Errorf("jdcloud: %s", message)
			}
		}
		return nil, fmt.Errorf("jdcloud: request failed with status %d", resp.StatusCode)
	}
	if result := asMap(payload["result"]); result != nil {
		return result, nil
	}
	return payload, nil
}

func (j *jdcloud) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := j.request(ctx, http.MethodGet, "/domain", map[string]any{
			"pageNumber": page,
			"pageSize":   100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["dataList"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["domainName"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["id"]), Name: name})
		}
		if len(items) < 100 || page*100 >= asInt(data["totalCount"]) {
			break
		}
	}
	return domains, nil
}

func jdcloudFullName(name, domainName string) string {
	if name == "" || name == "@" {
		return domainName
	}
	return name + "." + domainName
}

func jdcloudRelativeName(name, domainName string) string {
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

func (j *jdcloud) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		data, err := j.request(ctx, http.MethodGet, "/domain/"+domain.ID+"/ResourceRecord", map[string]any{
			"pageNumber": page,
			"pageSize":   99,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["dataList"])
		for _, item := range items {
			row := asMap(item)
			recordType := asString(row["type"])
			value := asString(row["hostValue"])
			var priority *int
			if recordType == "SRV" {
				value = fmt.Sprintf("%s %s %s %s",
					asString(row["mxPriority"]), asString(row["weight"]),
					asString(row["port"]), asString(row["hostValue"]))
			} else if recordType == "MX" {
				if parsed := asInt(row["mxPriority"]); parsed != 0 {
					priority = &parsed
				}
			}
			records = append(records, Record{
				ID:       asString(row["id"]),
				Type:     recordType,
				Name:     jdcloudFullName(asString(row["hostRecord"]), domain.Name),
				Value:    value,
				TTL:      asInt(row["ttl"]),
				Priority: priority,
			})
		}
		if len(items) < 99 || page*99 >= asInt(data["totalCount"]) {
			break
		}
	}
	return records, nil
}

func jdcloudRecordRequest(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	request := map[string]any{
		"hostRecord": jdcloudRelativeName(input.Name, domain.Name),
		"type":       recordType,
		"hostValue":  value,
		"viewValue":  0,
		"ttl":        ttl,
	}
	switch recordType {
	case "MX":
		mx := 1
		if input.Priority != nil {
			mx = *input.Priority
		}
		request["mxPriority"] = mx
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) == 4 {
			request["mxPriority"] = asInt(parts[0])
			request["weight"] = asInt(parts[1])
			request["port"] = asInt(parts[2])
			request["hostValue"] = parts[3]
		}
	}
	return request
}

func jdcloudResult(id string, input RecordInput) Record {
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

func (j *jdcloud) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := j.request(ctx, http.MethodPost, "/domain/"+domain.ID+"/ResourceRecord",
		map[string]any{"req": jdcloudRecordRequest(domain, input)})
	if err != nil {
		return Record{}, err
	}
	id := ""
	if list := asMap(data["dataList"]); list != nil {
		id = asString(list["id"])
	} else if items := asSlice(data["dataList"]); len(items) > 0 {
		id = asString(asMap(items[0])["id"])
	}
	return jdcloudResult(id, input), nil
}

func (j *jdcloud) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	request := jdcloudRecordRequest(domain, input)
	request["domainName"] = domain.Name
	if _, err := j.request(ctx, http.MethodPut,
		"/domain/"+domain.ID+"/ResourceRecord/"+recordID,
		map[string]any{"req": request}); err != nil {
		return Record{}, err
	}
	return jdcloudResult(recordID, input), nil
}

func (j *jdcloud) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := j.request(ctx, http.MethodDelete, "/domain/"+domain.ID+"/ResourceRecord/"+recordID, nil)
	return err
}
