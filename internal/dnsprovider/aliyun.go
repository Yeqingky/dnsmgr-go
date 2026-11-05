package dnsprovider

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func asMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func asSlice(value any) []any {
	result, _ := value.([]any)
	return result
}

func asString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func asInt(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case string:
		parsed, _ := strconv.Atoi(typed)
		return parsed
	default:
		parsed, _ := strconv.Atoi(fmt.Sprint(value))
		return parsed
	}
}

type aliyun struct {
	baseURL         string
	accessKeyID     string
	accessKeySecret string
	client          *http.Client
}

func aliyunMeta() Meta {
	return Meta{
		Type: "aliyun",
		Name: "阿里云 DNS",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "AccessKeySecret", Label: "AccessKey Secret", Type: "password", Required: true, Secret: true},
		},
	}
}

func newAliyun(config map[string]string) (Provider, error) {
	accessKeyID := strings.TrimSpace(config["AccessKeyId"])
	accessKeySecret := strings.TrimSpace(config["AccessKeySecret"])
	if accessKeyID == "" || accessKeySecret == "" {
		return nil, fmt.Errorf("aliyun: AccessKeyId and AccessKeySecret are required")
	}
	return &aliyun{
		baseURL:         "https://alidns.aliyuncs.com",
		accessKeyID:     accessKeyID,
		accessKeySecret: accessKeySecret,
		client:          &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func aliyunPercentEncode(value string) string {
	encoded := url.QueryEscape(value)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

func aliyunSign(values url.Values, secret, method string) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		if key == "Signature" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var canonical strings.Builder
	for _, key := range keys {
		if canonical.Len() > 0 {
			canonical.WriteByte('&')
		}
		canonical.WriteString(aliyunPercentEncode(key))
		canonical.WriteByte('=')
		canonical.WriteString(aliyunPercentEncode(values.Get(key)))
	}
	stringToSign := method + "&%2F&" + aliyunPercentEncode(canonical.String())

	mac := hmac.New(sha1.New, []byte(secret+"&"))
	mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func randomNonce() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return hex.EncodeToString(buf)
}

func aliyunRequest(ctx context.Context, client *http.Client, baseURL, version,
	accessKeyID, accessKeySecret, method, action string, params url.Values) (map[string]any, error) {
	values := url.Values{}
	for key, items := range params {
		for _, item := range items {
			values.Add(key, item)
		}
	}
	values.Set("Action", action)
	values.Set("Format", "JSON")
	values.Set("Version", version)
	values.Set("AccessKeyId", accessKeyID)
	values.Set("SignatureMethod", "HMAC-SHA1")
	values.Set("Timestamp", time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	values.Set("SignatureVersion", "1.0")
	values.Set("SignatureNonce", randomNonce())
	values.Set("Signature", aliyunSign(values, accessKeySecret, method))

	target := baseURL + "/"
	var body io.Reader
	if method == http.MethodGet {
		target += "?" + values.Encode()
	} else {
		body = strings.NewReader(values.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("aliyun: decode response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		message := asString(payload["Message"])
		if message == "" {
			message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("aliyun: %s", message)
	}
	return payload, nil
}

func (a *aliyun) request(ctx context.Context, action string, params url.Values) (map[string]any, error) {
	return aliyunRequest(ctx, a.client, a.baseURL, "2015-01-09",
		a.accessKeyID, a.accessKeySecret, http.MethodPost, action, params)
}

func (a *aliyun) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := a.request(ctx, "DescribeDomains", url.Values{
			"PageNumber": {strconv.Itoa(page)},
			"PageSize":   {"100"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(asMap(data["Domains"])["Domain"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["DomainName"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["DomainId"]), Name: name})
		}
		if len(items) < 100 || page*100 >= asInt(data["TotalCount"]) {
			break
		}
	}
	return domains, nil
}

func aliyunFullName(rr, domainName string) string {
	if rr == "" || rr == "@" {
		return domainName
	}
	return rr + "." + domainName
}

func aliyunRelativeName(name, domainName string) string {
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

func (a *aliyun) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		data, err := a.request(ctx, "DescribeDomainRecords", url.Values{
			"DomainName": {domain.Name},
			"PageNumber": {strconv.Itoa(page)},
			"PageSize":   {"100"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(asMap(data["DomainRecords"])["Record"])
		for _, item := range items {
			row := asMap(item)
			var priority *int
			if value := asInt(row["Priority"]); value != 0 {
				priority = &value
			}
			records = append(records, Record{
				ID:       asString(row["RecordId"]),
				Type:     asString(row["Type"]),
				Name:     aliyunFullName(asString(row["RR"]), domain.Name),
				Value:    asString(row["Value"]),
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

func aliyunRecordParams(domain RemoteDomain, input RecordInput) url.Values {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := url.Values{
		"DomainName": {domain.Name},
		"RR":         {aliyunRelativeName(input.Name, domain.Name)},
		"Type":       {recordType},
		"Value":      {strings.TrimSpace(input.Value)},
		"Line":       {"default"},
		"TTL":        {strconv.Itoa(ttl)},
	}
	if recordType == "MX" && input.Priority != nil {
		params.Set("Priority", strconv.Itoa(*input.Priority))
	}
	return params
}

func aliyunRecordResult(id string, input RecordInput) Record {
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

func (a *aliyun) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := a.request(ctx, "AddDomainRecord", aliyunRecordParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	recordID := asString(data["RecordId"])
	if input.Comment != "" && recordID != "" {
		if _, err := a.request(ctx, "UpdateDomainRecordRemark", url.Values{
			"RecordId": {recordID},
			"Remark":   {input.Comment},
		}); err != nil {
			return Record{}, err
		}
	}
	return aliyunRecordResult(recordID, input), nil
}

func (a *aliyun) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := aliyunRecordParams(domain, input)
	params.Set("RecordId", recordID)
	if _, err := a.request(ctx, "UpdateDomainRecord", params); err != nil {
		return Record{}, err
	}
	if _, err := a.request(ctx, "UpdateDomainRecordRemark", url.Values{
		"RecordId": {recordID},
		"Remark":   {input.Comment},
	}); err != nil {
		return Record{}, err
	}
	return aliyunRecordResult(recordID, input), nil
}

func (a *aliyun) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := a.request(ctx, "DeleteDomainRecord", url.Values{"RecordId": {recordID}})
	return err
}
