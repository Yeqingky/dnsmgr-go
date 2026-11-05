package dnsprovider

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type dnsmgrClient struct {
	baseURL string
	uid     string
	key     string
	client  *http.Client
}

func dnsmgrMeta() Meta {
	return Meta{
		Type: "dnsmgr",
		Name: "彩虹聚合 DNS",
		Fields: []Field{
			{Key: "base_url", Label: "面板地址", Type: "text", Placeholder: "https://dns.example.com", Required: true},
			{Key: "uid", Label: "用户 ID", Type: "text", Required: true},
			{Key: "key", Label: "API 密钥", Type: "password", Required: true, Secret: true},
		},
	}
}

func newDNSMgr(config map[string]string) (Provider, error) {
	baseURL := strings.TrimSuffix(strings.TrimSpace(config["base_url"]), "/")
	uid := strings.TrimSpace(config["uid"])
	key := strings.TrimSpace(config["key"])
	if baseURL == "" || uid == "" || key == "" {
		return nil, fmt.Errorf("dnsmgr: base_url, uid and key are required")
	}
	return &dnsmgrClient{
		baseURL: baseURL,
		uid:     uid,
		key:     key,
		client:  &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (d *dnsmgrClient) post(ctx context.Context, path string, params url.Values) (json.RawMessage, error) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	sum := md5.Sum([]byte(d.uid + timestamp + d.key))

	form := url.Values{}
	for key, values := range params {
		for _, value := range values {
			form.Add(key, value)
		}
	}
	form.Set("uid", d.uid)
	form.Set("timestamp", timestamp)
	form.Set("sign", hex.EncodeToString(sum[:]))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		Code  *int            `json:"code"`
		Msg   string          `json:"msg"`
		Data  json.RawMessage `json:"data"`
		Rows  json.RawMessage `json:"rows"`
		Total *int            `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("dnsmgr: decode response: %w", err)
	}
	if payload.Code != nil && *payload.Code != 0 {
		message := payload.Msg
		if message == "" {
			message = fmt.Sprintf("code %d", *payload.Code)
		}
		return nil, fmt.Errorf("dnsmgr: %s", message)
	}
	if payload.Rows != nil && payload.Total != nil {
		combined, _ := json.Marshal(map[string]any{
			"rows":  payload.Rows,
			"total": *payload.Total,
		})
		return combined, nil
	}
	if payload.Code == nil && payload.Msg != "" {
		return nil, fmt.Errorf("dnsmgr: %s", payload.Msg)
	}
	return payload.Data, nil
}

type dnsmgrDomain struct {
	ID          any    `json:"id"`
	Name        string `json:"name"`
	RecordCount int    `json:"recordcount"`
}

func (d *dnsmgrClient) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for offset := 0; ; offset += 100 {
		raw, err := d.post(ctx, "/api/domain", url.Values{
			"offset": {strconv.Itoa(offset)},
			"limit":  {"100"},
		})
		if err != nil {
			return nil, err
		}
		var payload struct {
			Rows  []dnsmgrDomain `json:"rows"`
			Total int            `json:"total"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("dnsmgr: decode domains: %w", err)
		}
		for _, row := range payload.Rows {
			domains = append(domains, RemoteDomain{
				ID:   fmt.Sprint(row.ID),
				Name: row.Name,
			})
		}
		if len(payload.Rows) == 0 || offset+len(payload.Rows) >= payload.Total {
			break
		}
	}
	return domains, nil
}

type dnsmgrRecord struct {
	RecordID any    `json:"RecordId"`
	Domain   string `json:"Domain"`
	Name     string `json:"Name"`
	Type     string `json:"Type"`
	Value    string `json:"Value"`
	TTL      int    `json:"TTL"`
	MX       any    `json:"MX"`
	Remark   string `json:"Remark"`
}

func dnsmgrRelativeName(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	domainName = strings.TrimSuffix(strings.TrimSpace(domainName), ".")
	if name == "" || strings.EqualFold(name, domainName) {
		return "@"
	}
	suffix := "." + domainName
	if strings.HasSuffix(strings.ToLower(name), strings.ToLower(suffix)) {
		return name[:len(name)-len(suffix)]
	}
	return name
}

func dnsmgrFullName(name, domainName string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "@" {
		return domainName
	}
	if strings.EqualFold(name, domainName) ||
		strings.HasSuffix(strings.ToLower(name), "."+strings.ToLower(domainName)) {
		return strings.TrimSuffix(name, ".")
	}
	return name + "." + domainName
}

func dnsmgrPriority(value any) *int {
	if value == nil {
		return nil
	}
	text := fmt.Sprint(value)
	if text == "" || text == "0" {
		return nil
	}
	parsed, err := strconv.Atoi(text)
	if err != nil {
		return nil
	}
	return &parsed
}

func (d *dnsmgrClient) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for offset := 0; ; offset += 100 {
		raw, err := d.post(ctx, "/api/record/data/"+domain.ID, url.Values{
			"offset": {strconv.Itoa(offset)},
			"limit":  {"100"},
		})
		if err != nil {
			return nil, err
		}
		var payload struct {
			Rows  []dnsmgrRecord `json:"rows"`
			Total int            `json:"total"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("dnsmgr: decode records: %w", err)
		}
		for _, row := range payload.Rows {
			records = append(records, Record{
				ID:       fmt.Sprint(row.RecordID),
				Type:     strings.ToUpper(row.Type),
				Name:     dnsmgrFullName(row.Name, domain.Name),
				Value:    row.Value,
				TTL:      row.TTL,
				Priority: dnsmgrPriority(row.MX),
				Comment:  row.Remark,
			})
		}
		if len(payload.Rows) == 0 || offset+len(payload.Rows) >= payload.Total {
			break
		}
	}
	return records, nil
}

func (d *dnsmgrClient) recordParams(domain RemoteDomain, input RecordInput) url.Values {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := url.Values{
		"name":  {dnsmgrRelativeName(input.Name, domain.Name)},
		"type":  {recordType},
		"value": {strings.TrimSpace(input.Value)},
		"line":  {"default"},
		"ttl":   {strconv.Itoa(ttl)},
	}
	if recordType == "MX" && input.Priority != nil {
		params.Set("mx", strconv.Itoa(*input.Priority))
	}
	if input.Comment != "" {
		params.Set("remark", input.Comment)
	}
	return params
}

func dnsmgrRecordResult(id string, input RecordInput) Record {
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

func (d *dnsmgrClient) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	raw, err := d.post(ctx, "/api/record/add/"+domain.ID, d.recordParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	id := ""
	if len(raw) > 0 {
		var value any
		if json.Unmarshal(raw, &value) == nil {
			id = fmt.Sprint(value)
		}
	}
	return dnsmgrRecordResult(id, input), nil
}

func (d *dnsmgrClient) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := d.recordParams(domain, input)
	params.Set("recordid", recordID)
	if _, err := d.post(ctx, "/api/record/update/"+domain.ID, params); err != nil {
		return Record{}, err
	}
	return dnsmgrRecordResult(recordID, input), nil
}

func (d *dnsmgrClient) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := d.post(ctx, "/api/record/delete/"+domain.ID, url.Values{
		"recordid": {recordID},
	})
	return err
}
