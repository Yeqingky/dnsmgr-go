package dnsprovider

import (
	"context"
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

type huoshan struct {
	baseURL   string
	endpoint  string
	accessKey string
	secretKey string
	service   string
	version   string
	region    string
	client    *http.Client
}

func huoshanMeta() Meta {
	return Meta{
		Type: "huoshan",
		Name: "火山引擎 DNS",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "SecretAccessKey", Label: "Secret Access Key", Type: "password", Required: true, Secret: true},
			{Key: "region", Label: "地域", Type: "text", Placeholder: "cn-north-1", Help: "留空使用 cn-north-1"},
		},
	}
}

func newHuoshan(config map[string]string) (Provider, error) {
	accessKey := strings.TrimSpace(config["AccessKeyId"])
	secretKey := strings.TrimSpace(config["SecretAccessKey"])
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("huoshan: AccessKeyId and SecretAccessKey are required")
	}
	region := strings.TrimSpace(config["region"])
	if region == "" {
		region = "cn-north-1"
	}
	endpoint := "open.volcengineapi.com"
	return &huoshan{
		baseURL:   "https://" + endpoint,
		endpoint:  endpoint,
		accessKey: accessKey,
		secretKey: secretKey,
		service:   "DNS",
		version:   "2018-08-01",
		region:    region,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func volcengineSignature(accessKey, secretKey, service, region, method string,
	query url.Values, headers map[string]string, body string, timestamp time.Time) string {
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

	canonicalRequest := method + "\n/\n" +
		baiduCanonicalQuery(query) + "\n" +
		canonicalHeaders.String() + "\n" +
		signedHeaders + "\n" +
		sha256Hex([]byte(body))

	date := timestamp.UTC().Format("20060102T150405Z")
	shortDate := date[:8]
	scope := shortDate + "/" + region + "/" + service + "/request"
	stringToSign := "HMAC-SHA256\n" + date + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))

	kDate := hmacSHA256([]byte(secretKey), shortDate)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	return "HMAC-SHA256 Credential=" + accessKey + "/" + scope +
		", SignedHeaders=" + signedHeaders +
		", Signature=" + signature
}

func (h *huoshan) request(ctx context.Context, method, action string, params map[string]any) (map[string]any, error) {
	query := url.Values{
		"Action":  {action},
		"Version": {h.version},
	}
	var body string
	if method == http.MethodGet {
		for key, value := range params {
			if value != nil {
				query.Set(key, fmt.Sprint(value))
			}
		}
	} else if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		body = string(raw)
	}

	now := time.Now().UTC()
	headers := map[string]string{
		"Host":   h.endpoint,
		"X-Date": now.Format("20060102T150405Z"),
	}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	authorization := volcengineSignature(h.accessKey, h.secretKey, h.service, h.region,
		method, query, headers, body, now)

	req, err := http.NewRequestWithContext(ctx, method,
		h.baseURL+"/?"+query.Encode(), strings.NewReader(body))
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
	req.Header.Set("Authorization", authorization)

	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		ResponseMetadata struct {
			Error map[string]any `json:"Error"`
		} `json:"ResponseMetadata"`
		Result map[string]any `json:"Result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("huoshan: decode response: %w", err)
	}
	if apiError := payload.ResponseMetadata.Error; apiError != nil {
		message := asString(apiError["MessageCN"])
		if message == "" {
			message = asString(apiError["Message"])
		}
		if message != "" {
			return nil, fmt.Errorf("huoshan: %s", message)
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("huoshan: request failed with status %d", resp.StatusCode)
	}
	if payload.Result == nil {
		payload.Result = map[string]any{}
	}
	return payload.Result, nil
}

func (h *huoshan) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := h.request(ctx, http.MethodGet, "ListZones", map[string]any{
			"PageNumber": page,
			"PageSize":   100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["Zones"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["ZoneName"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["ZID"]), Name: name})
		}
		if len(items) < 100 || page*100 >= asInt(data["Total"]) {
			break
		}
	}
	return domains, nil
}

func (h *huoshan) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		data, err := h.request(ctx, http.MethodGet, "ListRecords", map[string]any{
			"ZID":         asInt(domain.ID),
			"PageNumber":  page,
			"PageSize":    100,
			"SearchOrder": "desc",
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["Records"])
		for _, item := range items {
			row := asMap(item)
			value := asString(row["Value"])
			var priority *int
			if asString(row["Type"]) == "MX" {
				parts := strings.SplitN(value, " ", 2)
				if len(parts) == 2 {
					if parsed, err := strconv.Atoi(parts[0]); err == nil {
						priority = &parsed
					}
					value = parts[1]
				}
			}
			records = append(records, Record{
				ID:       asString(row["RecordID"]),
				Type:     asString(row["Type"]),
				Name:     asString(row["Host"]),
				Value:    value,
				TTL:      asInt(row["TTL"]),
				Priority: priority,
				Comment:  asString(row["Remark"]),
			})
		}
		if len(items) < 100 || page*100 >= asInt(data["TotalCount"]) {
			break
		}
	}
	return records, nil
}

func huoshanParams(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	if recordType == "MX" {
		mx := 1
		if input.Priority != nil {
			mx = *input.Priority
		}
		value = strconv.Itoa(mx) + " " + value
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
	if name == "" || strings.EqualFold(name, domain.Name) {
		name = "@"
	} else if suffix := "." + domain.Name; strings.HasSuffix(strings.ToLower(name), strings.ToLower(suffix)) {
		name = name[:len(name)-len(suffix)]
	}
	return map[string]any{
		"ZID":    asInt(domain.ID),
		"Host":   name,
		"Type":   recordType,
		"Value":  value,
		"Line":   "0",
		"TTL":    ttl,
		"Remark": input.Comment,
	}
}

func huoshanResult(id string, input RecordInput) Record {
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

func (h *huoshan) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := h.request(ctx, http.MethodPost, "CreateRecord", huoshanParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	return huoshanResult(asString(data["RecordID"]), input), nil
}

func (h *huoshan) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := huoshanParams(domain, input)
	params["RecordID"] = recordID
	if _, err := h.request(ctx, http.MethodPost, "UpdateRecord", params); err != nil {
		return Record{}, err
	}
	return huoshanResult(recordID, input), nil
}

func (h *huoshan) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := h.request(ctx, http.MethodPost, "DeleteRecord", map[string]any{"RecordID": recordID})
	return err
}
