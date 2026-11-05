package dnsprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type bt struct {
	baseURL   string
	accountID string
	accessKey string
	secretKey string
	client    *http.Client
}

func btMeta() Meta {
	return Meta{
		Type: "bt",
		Name: "宝塔域名",
		Fields: []Field{
			{Key: "account_id", Label: "Account ID", Type: "text", Required: true},
			{Key: "access_key", Label: "Access Key", Type: "text", Required: true},
			{Key: "secret_key", Label: "Secret Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newBT(config map[string]string) (Provider, error) {
	accountID := strings.TrimSpace(config["account_id"])
	accessKey := strings.TrimSpace(config["access_key"])
	secretKey := strings.TrimSpace(config["secret_key"])
	if accountID == "" || accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("bt: account_id, access_key and secret_key are required")
	}
	return &bt{
		baseURL:   "https://dmp.bt.cn",
		accountID: accountID,
		accessKey: accessKey,
		secretKey: secretKey,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// phpJSONEncode mirrors PHP json_encode defaults: no HTML escaping, slashes
// escaped as \/ and non-ASCII characters escaped as \uXXXX.
func phpJSONEncode(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	raw := strings.TrimSuffix(buffer.String(), "\n")
	raw = strings.ReplaceAll(raw, "/", `\/`)

	var escaped strings.Builder
	escaped.Grow(len(raw))
	for _, char := range raw {
		if char < 128 {
			escaped.WriteRune(char)
			continue
		}
		if char > 0xFFFF {
			char -= 0x10000
			high := 0xD800 + (char >> 10)
			low := 0xDC00 + (char & 0x3FF)
			fmt.Fprintf(&escaped, `\u%04x\u%04x`, high, low)
			continue
		}
		fmt.Fprintf(&escaped, `\u%04x`, char)
	}
	return escaped.String(), nil
}

func btSignature(accountID, timestamp, path, body, secretKey string) string {
	signingString := accountID + "\n" + timestamp + "\nPOST\n" + path + "\n" + body
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(signingString))
	return hex.EncodeToString(mac.Sum(nil))
}

func (b *bt) request(ctx context.Context, path string, payload any) (map[string]any, error) {
	body, err := phpJSONEncode(payload)
	if err != nil {
		return nil, err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := btSignature(b.accountID, timestamp, path, body, b.secretKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Account-ID", b.accountID)
	req.Header.Set("X-Access-Key", b.accessKey)
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Signature", signature)

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("bt: 返回数据解析失败")
	}
	if envelope.Code != 0 {
		message := envelope.Msg
		if message == "" {
			message = fmt.Sprintf("code %d", envelope.Code)
		}
		return nil, fmt.Errorf("bt: %s", message)
	}
	if envelope.Data == nil {
		envelope.Data = map[string]any{}
	}
	return envelope.Data, nil
}

func btDomainParts(domain RemoteDomain) (string, string) {
	parts := strings.SplitN(domain.ID, "|", 2)
	if len(parts) == 2 && parts[1] != "" {
		return parts[0], parts[1]
	}
	return parts[0], "1"
}

func (b *bt) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := b.request(ctx, "/api/v1/dns/manage/list_domains", map[string]any{
			"p":    page,
			"rows": 100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["data"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["full_domain"])
			localID := row["local_id"]
			if name == "" || localID == nil {
				continue
			}
			domainType := row["domain_type"]
			if domainType == nil || asString(domainType) == "" {
				domainType = 1
			}
			domains = append(domains, RemoteDomain{
				ID:   fmt.Sprintf("%v|%v", localID, domainType),
				Name: name,
			})
		}
		if len(items) < 100 || page*100 >= asInt(data["total"]) {
			break
		}
	}
	return domains, nil
}

func btFullName(name, domainName string) string {
	if name == "" || name == "@" {
		return domainName
	}
	return name + "." + domainName
}

func btRelativeName(name, domainName string) string {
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

func (b *bt) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	domainID, domainType := btDomainParts(domain)
	records := []Record{}
	for page := 1; ; page++ {
		data, err := b.request(ctx, "/api/v1/dns/record/list", map[string]any{
			"domain_id":   domainID,
			"domain_type": domainType,
			"p":           page,
			"rows":        100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["data"])
		for _, item := range items {
			row := asMap(item)
			recordType := strings.ToUpper(asString(row["type"]))
			var priority *int
			if recordType == "MX" {
				if value := asInt(row["MX"]); value != 0 {
					priority = &value
				}
			}
			records = append(records, Record{
				ID:       asString(row["record_id"]),
				Type:     recordType,
				Name:     btFullName(asString(row["record"]), domain.Name),
				Value:    asString(row["value"]),
				TTL:      asInt(row["TTL"]),
				Priority: priority,
				Comment:  asString(row["remark"]),
			})
		}
		if len(items) < 100 || page*100 >= asInt(data["count"]) {
			break
		}
	}
	return records, nil
}

func btRecordPayload(domain RemoteDomain, input RecordInput) map[string]any {
	domainID, domainType := btDomainParts(domain)
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	mx := 1
	if recordType == "MX" && input.Priority != nil {
		mx = *input.Priority
	}
	return map[string]any{
		"domain_id":   domainID,
		"domain_type": domainType,
		"type":        recordType,
		"record":      btRelativeName(input.Name, domain.Name),
		"value":       strings.TrimSpace(input.Value),
		"ttl":         ttl,
		"view_id":     0,
		"remark":      input.Comment,
		"mx":          mx,
	}
}

func btResult(id string, input RecordInput) Record {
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

func (b *bt) lookupRecordID(ctx context.Context, domain RemoteDomain, input RecordInput) string {
	records, err := b.ListRecords(ctx, domain)
	if err != nil {
		return ""
	}
	name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	for _, record := range records {
		if strings.EqualFold(record.Name, name) && record.Type == recordType &&
			record.Value == value && record.Comment == input.Comment {
			return record.ID
		}
	}
	return ""
}

func (b *bt) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	if _, err := b.request(ctx, "/api/v1/dns/record/create", btRecordPayload(domain, input)); err != nil {
		return Record{}, err
	}
	return btResult(b.lookupRecordID(ctx, domain, input), input), nil
}

func (b *bt) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	payload := btRecordPayload(domain, input)
	payload["record_id"] = recordID
	if _, err := b.request(ctx, "/api/v1/dns/record/update", payload); err != nil {
		return Record{}, err
	}
	return btResult(recordID, input), nil
}

func (b *bt) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	domainID, domainType := btDomainParts(domain)
	_, err := b.request(ctx, "/api/v1/dns/record/delete", map[string]any{
		"id":          recordID,
		"domain_id":   domainID,
		"domain_type": domainType,
	})
	return err
}
