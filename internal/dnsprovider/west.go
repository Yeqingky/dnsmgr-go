package dnsprovider

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type west struct {
	baseURL     string
	username    string
	apiPassword string
	client      *http.Client
}

func westMeta() Meta {
	return Meta{
		Type: "west",
		Name: "西部数码",
		Fields: []Field{
			{Key: "username", Label: "用户名", Type: "text", Required: true},
			{Key: "api_password", Label: "API 密码", Type: "password", Required: true, Secret: true},
		},
	}
}

func newWest(config map[string]string) (Provider, error) {
	username := strings.TrimSpace(config["username"])
	apiPassword := strings.TrimSpace(config["api_password"])
	if username == "" || apiPassword == "" {
		return nil, fmt.Errorf("west: username and api_password are required")
	}
	return &west{
		baseURL:     "https://api.west.cn/api/v2",
		username:    username,
		apiPassword: apiPassword,
		client:      &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func westToken(username, apiPassword, timestamp string) string {
	sum := md5.Sum([]byte(username + apiPassword + timestamp))
	return hex.EncodeToString(sum[:])
}

func (w *west) request(ctx context.Context, path string, params url.Values) (map[string]any, error) {
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	form := url.Values{}
	for key, values := range params {
		for _, value := range values {
			form.Add(key, value)
		}
	}
	form.Set("username", w.username)
	form.Set("time", timestamp)
	form.Set("token", westToken(w.username, w.apiPassword, timestamp))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		Result int            `json:"result"`
		Msg    string         `json:"msg"`
		Data   map[string]any `json:"data"`
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	decoded, decodeErr := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
	if decodeErr == nil {
		raw = decoded
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("west: decode response: %w", err)
	}
	if payload.Result != 200 {
		message := payload.Msg
		if message == "" {
			message = fmt.Sprintf("result %d", payload.Result)
		}
		return nil, fmt.Errorf("west: %s", message)
	}
	if payload.Data == nil {
		payload.Data = map[string]any{}
	}
	return payload.Data, nil
}

func (w *west) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := w.request(ctx, "/domain/", url.Values{
			"act":   {"getdomains"},
			"page":  {strconv.Itoa(page)},
			"limit": {"100"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["items"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["domain"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: name, Name: name})
		}
		if len(items) < 100 || page*100 >= asInt(data["total"]) {
			break
		}
	}
	return domains, nil
}

func westFullName(name, domainName string) string {
	if name == "" || name == "@" {
		return domainName
	}
	return name + "." + domainName
}

func westRelativeName(name, domainName string) string {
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

func (w *west) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		data, err := w.request(ctx, "/domain/", url.Values{
			"act":    {"getdnsrecord"},
			"domain": {domain.Name},
			"pageno": {strconv.Itoa(page)},
			"limit":  {"100"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["items"])
		for _, item := range items {
			row := asMap(item)
			var priority *int
			if level := asInt(row["level"]); level != 0 {
				priority = &level
			}
			records = append(records, Record{
				ID:       asString(row["id"]),
				Type:     asString(row["type"]),
				Name:     westFullName(asString(row["item"]), domain.Name),
				Value:    asString(row["value"]),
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

func westParams(domain RemoteDomain, input RecordInput) url.Values {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	mx := 1
	if input.Priority != nil {
		mx = *input.Priority
	}
	return url.Values{
		"domain": {domain.Name},
		"host":   {westRelativeName(input.Name, domain.Name)},
		"type":   {recordType},
		"value":  {strings.TrimSpace(input.Value)},
		"level":  {strconv.Itoa(mx)},
		"ttl":    {strconv.Itoa(ttl)},
		"line":   {"0"},
	}
}

func westResult(id string, input RecordInput) Record {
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

func (w *west) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	params := westParams(domain, input)
	params.Set("act", "adddnsrecord")
	data, err := w.request(ctx, "/domain/", params)
	if err != nil {
		return Record{}, err
	}
	return westResult(asString(data["id"]), input), nil
}

func (w *west) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := westParams(domain, input)
	params.Del("host")
	params.Set("act", "moddnsrecord")
	params.Set("id", recordID)
	if _, err := w.request(ctx, "/domain/", params); err != nil {
		return Record{}, err
	}
	return westResult(recordID, input), nil
}

func (w *west) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := w.request(ctx, "/domain/", url.Values{
		"act":    {"deldnsrecord"},
		"domain": {domain.Name},
		"id":     {recordID},
	})
	return err
}
