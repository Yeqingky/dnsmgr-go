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

type technitium struct {
	baseURL string
	token   string
	client  *http.Client
}

func technitiumMeta() Meta {
	return Meta{
		Type: "technitium",
		Name: "Technitium DNS",
		Fields: []Field{
			{Key: "url", Label: "面板地址", Type: "text", Placeholder: "http://127.0.0.1:5380", Required: true},
			{Key: "token", Label: "API Token", Type: "password", Required: true, Secret: true},
		},
	}
}

func newTechnitium(config map[string]string) (Provider, error) {
	baseURL := strings.TrimSuffix(strings.TrimSpace(config["url"]), "/")
	token := strings.TrimSpace(config["token"])
	if baseURL == "" || token == "" {
		return nil, fmt.Errorf("technitium: url and token are required")
	}
	return &technitium{
		baseURL: baseURL + "/api",
		token:   token,
		client:  &http.Client{Timeout: 20 * time.Second},
	}, nil
}

func (t *technitium) do(ctx context.Context, method, path string, params url.Values) (map[string]any, error) {
	values := url.Values{}
	for key, items := range params {
		for _, item := range items {
			values.Add(key, item)
		}
	}
	values.Set("token", t.token)

	target := t.baseURL + path
	var body []byte
	if method == http.MethodGet || method == http.MethodDelete {
		target += "?" + values.Encode()
	} else {
		body = []byte(values.Encode())
	}

	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		Status       string         `json:"status"`
		ErrorMessage string         `json:"errorMessage"`
		Response     map[string]any `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("technitium: decode response: %w", err)
	}
	if payload.Status != "ok" {
		if payload.ErrorMessage != "" {
			return nil, fmt.Errorf("technitium: %s", payload.ErrorMessage)
		}
		return nil, fmt.Errorf("technitium: API request failed with status %d", resp.StatusCode)
	}
	return payload.Response, nil
}

func (t *technitium) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	response, err := t.do(ctx, http.MethodGet, "/zones/list", url.Values{})
	if err != nil {
		return nil, err
	}
	zones, _ := response["zones"].([]any)
	domains := make([]RemoteDomain, 0, len(zones))
	for _, item := range zones {
		zone, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := zone["name"].(string)
		if name == "" {
			continue
		}
		domains = append(domains, RemoteDomain{ID: name, Name: name})
	}
	return domains, nil
}

type technitiumRecord struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	TTL      int            `json:"ttl"`
	Disabled bool           `json:"disabled"`
	RData    map[string]any `json:"rData"`
	Comments string         `json:"comments"`
}

func technitiumRecordID(record technitiumRecord) string {
	raw, _ := json.Marshal(record)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeTechnitiumRecordID(id string) (technitiumRecord, error) {
	var record technitiumRecord
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return record, fmt.Errorf("technitium: invalid record id")
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return record, fmt.Errorf("technitium: invalid record id")
	}
	return record, nil
}

func technitiumString(rData map[string]any, key string) string {
	value, ok := rData[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func technitiumValue(recordType string, rData map[string]any) (string, *int) {
	switch recordType {
	case "A", "AAAA":
		return technitiumString(rData, "ipAddress"), nil
	case "CNAME":
		return technitiumString(rData, "cname"), nil
	case "NS":
		return technitiumString(rData, "nameServer"), nil
	case "MX":
		priority, err := strconv.Atoi(technitiumString(rData, "preference"))
		if err != nil {
			priority = 1
		}
		return technitiumString(rData, "exchange"), &priority
	case "TXT":
		return technitiumString(rData, "text"), nil
	case "SRV":
		return strings.TrimSpace(strings.Join([]string{
			technitiumString(rData, "priority"),
			technitiumString(rData, "weight"),
			technitiumString(rData, "port"),
			technitiumString(rData, "target"),
		}, " ")), nil
	case "PTR":
		return technitiumString(rData, "ptrName"), nil
	case "CAA":
		return fmt.Sprintf("%s %s \"%s\"",
			technitiumString(rData, "flags"),
			technitiumString(rData, "tag"),
			technitiumString(rData, "value")), nil
	case "ANAME":
		return technitiumString(rData, "aname"), nil
	case "DNAME":
		return technitiumString(rData, "dname"), nil
	case "APP":
		value := strings.TrimSpace(technitiumString(rData, "appName") + " " + technitiumString(rData, "classPath"))
		if extra := technitiumString(rData, "recordData"); extra != "" {
			value += " " + extra
		}
		return value, nil
	default:
		return "", nil
	}
}

func (t *technitium) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	response, err := t.do(ctx, http.MethodGet, "/zones/records/get", url.Values{
		"domain":   {domain.Name},
		"listZone": {"true"},
	})
	if err != nil {
		return nil, err
	}
	items, _ := response["records"].([]any)
	records := make([]Record, 0, len(items))
	for _, item := range items {
		raw, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := raw["name"].(string)
		recordType, _ := raw["type"].(string)
		ttl, _ := raw["ttl"].(float64)
		comments, _ := raw["comments"].(string)
		rData, _ := raw["rData"].(map[string]any)
		value, priority := technitiumValue(recordType, rData)
		record := technitiumRecord{
			Name: name, Type: recordType, TTL: int(ttl), RData: rData, Comments: comments,
		}
		records = append(records, Record{
			ID:       technitiumRecordID(record),
			Type:     recordType,
			Name:     name,
			Value:    value,
			TTL:      int(ttl),
			Priority: priority,
			Comment:  comments,
		})
	}
	return records, nil
}

type technitiumFieldNames struct {
	ipAddress  string
	cname      string
	nameServer string
	exchange   string
	preference string
	text       string
	priority   string
	weight     string
	port       string
	target     string
	ptrName    string
	flags      string
	tag        string
	value      string
	aname      string
	dname      string
}

var (
	technitiumAddNames = technitiumFieldNames{
		ipAddress: "ipAddress", cname: "cname", nameServer: "nameServer",
		exchange: "exchange", preference: "preference", text: "text",
		priority: "priority", weight: "weight", port: "port", target: "target",
		ptrName: "ptrName", flags: "flags", tag: "tag", value: "value",
		aname: "aname", dname: "dname",
	}
	technitiumNewNames = technitiumFieldNames{
		ipAddress: "newIpAddress", cname: "newCname", nameServer: "newNameServer",
		exchange: "newExchange", preference: "newPreference", text: "newText",
		priority: "newPriority", weight: "newWeight", port: "newPort", target: "newTarget",
		ptrName: "newPtrName", flags: "newFlags", tag: "newTag", value: "newValue",
		aname: "newAName", dname: "newDName",
	}
)

func technitiumFields(recordType, value string, priority *int, isNew bool) (url.Values, bool) {
	fields := url.Values{}
	names := technitiumAddNames
	if isNew {
		names = technitiumNewNames
	}
	value = strings.TrimSpace(value)
	switch recordType {
	case "A", "AAAA":
		fields.Set(names.ipAddress, value)
	case "CNAME":
		fields.Set(names.cname, value)
	case "NS":
		fields.Set(names.nameServer, value)
	case "MX":
		mx := 1
		if priority != nil {
			mx = *priority
		}
		fields.Set(names.exchange, value)
		fields.Set(names.preference, strconv.Itoa(mx))
	case "TXT":
		fields.Set(names.text, value)
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) != 4 {
			return nil, false
		}
		fieldNames := []string{names.priority, names.weight, names.port, names.target}
		for index, part := range parts {
			fields.Set(fieldNames[index], part)
		}
	case "PTR":
		fields.Set(names.ptrName, value)
	case "CAA":
		parts := strings.SplitN(value, " ", 3)
		if len(parts) != 3 {
			return nil, false
		}
		fields.Set(names.flags, parts[0])
		fields.Set(names.tag, parts[1])
		fields.Set(names.value, strings.Trim(parts[2], `"`))
	case "ANAME":
		fields.Set(names.aname, value)
	case "DNAME":
		fields.Set(names.dname, value)
	case "APP":
		parts := strings.SplitN(value, " ", 3)
		fields.Set("appName", parts[0])
		if len(parts) > 1 {
			fields.Set("classPath", parts[1])
		}
		if len(parts) > 2 {
			fields.Set("recordData", parts[2])
		}
	default:
		return nil, false
	}
	return fields, true
}

func technitiumRData(recordType, value string, priority *int) map[string]any {
	value = strings.TrimSpace(value)
	switch recordType {
	case "A", "AAAA":
		return map[string]any{"ipAddress": value}
	case "CNAME":
		return map[string]any{"cname": value}
	case "NS":
		return map[string]any{"nameServer": value}
	case "MX":
		mx := 1
		if priority != nil {
			mx = *priority
		}
		return map[string]any{"exchange": value, "preference": float64(mx)}
	case "TXT":
		return map[string]any{"text": value}
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) != 4 {
			return map[string]any{}
		}
		return map[string]any{
			"priority": parts[0], "weight": parts[1], "port": parts[2], "target": parts[3],
		}
	case "PTR":
		return map[string]any{"ptrName": value}
	case "CAA":
		parts := strings.SplitN(value, " ", 3)
		if len(parts) != 3 {
			return map[string]any{}
		}
		return map[string]any{
			"flags": parts[0], "tag": parts[1], "value": strings.Trim(parts[2], `"`),
		}
	case "ANAME":
		return map[string]any{"aname": value}
	case "DNAME":
		return map[string]any{"dname": value}
	case "APP":
		parts := strings.SplitN(value, " ", 3)
		data := map[string]any{"appName": parts[0]}
		if len(parts) > 1 {
			data["classPath"] = parts[1]
		}
		if len(parts) > 2 {
			data["recordData"] = parts[2]
		}
		return data
	default:
		return map[string]any{}
	}
}

func technitiumOldFields(record technitiumRecord) url.Values {
	switch record.Type {
	case "A", "AAAA":
		return url.Values{"ipAddress": {technitiumString(record.RData, "ipAddress")}}
	case "CNAME":
		return url.Values{"cname": {technitiumString(record.RData, "cname")}}
	case "NS":
		return url.Values{"nameServer": {technitiumString(record.RData, "nameServer")}}
	case "MX":
		return url.Values{
			"exchange":   {technitiumString(record.RData, "exchange")},
			"preference": {technitiumString(record.RData, "preference")},
		}
	case "TXT":
		return url.Values{"text": {technitiumString(record.RData, "text")}}
	case "SRV":
		return url.Values{
			"priority": {technitiumString(record.RData, "priority")},
			"weight":   {technitiumString(record.RData, "weight")},
			"port":     {technitiumString(record.RData, "port")},
			"target":   {technitiumString(record.RData, "target")},
		}
	case "PTR":
		return url.Values{"ptrName": {technitiumString(record.RData, "ptrName")}}
	case "CAA":
		return url.Values{
			"flags": {technitiumString(record.RData, "flags")},
			"tag":   {technitiumString(record.RData, "tag")},
			"value": {technitiumString(record.RData, "value")},
		}
	case "ANAME":
		return url.Values{"aname": {technitiumString(record.RData, "aname")}}
	case "DNAME":
		return url.Values{"dname": {technitiumString(record.RData, "dname")}}
	case "APP":
		return url.Values{
			"appName":    {technitiumString(record.RData, "appName")},
			"classPath":  {technitiumString(record.RData, "classPath")},
			"recordData": {technitiumString(record.RData, "recordData")},
		}
	default:
		return url.Values{}
	}
}

func technitiumRecordName(name string) string {
	return strings.TrimSuffix(strings.TrimSpace(name), ".")
}

func (t *technitium) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	fields, ok := technitiumFields(recordType, input.Value, input.Priority, false)
	if !ok {
		return Record{}, fmt.Errorf("technitium: 不支持的记录类型或参数解析失败")
	}
	fields.Set("domain", technitiumRecordName(input.Name))
	fields.Set("zone", domain.Name)
	fields.Set("type", recordType)
	fields.Set("ttl", strconv.Itoa(technitiumTTL(input.TTL)))
	if input.Comment != "" {
		fields.Set("comments", input.Comment)
	}
	if _, err := t.do(ctx, http.MethodPost, "/zones/records/add", fields); err != nil {
		return Record{}, err
	}
	record := technitiumRecord{
		Name: technitiumRecordName(input.Name), Type: recordType,
		TTL:      technitiumTTL(input.TTL),
		Comments: input.Comment,
		RData:    technitiumRData(recordType, input.Value, input.Priority),
	}
	return Record{
		ID: technitiumRecordID(record), Type: recordType, Name: record.Name,
		Value: strings.TrimSpace(input.Value), TTL: technitiumTTL(input.TTL),
		Priority: input.Priority, Comment: input.Comment,
	}, nil
}

func technitiumTTL(ttl int) int {
	if ttl <= 0 {
		return 600
	}
	return ttl
}

func (t *technitium) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	old, err := decodeTechnitiumRecordID(recordID)
	if err != nil {
		return Record{}, err
	}
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	name := technitiumRecordName(input.Name)
	ttl := technitiumTTL(input.TTL)

	if old.Type != recordType {
		if err := t.DeleteRecord(ctx, domain, recordID); err != nil {
			return Record{}, err
		}
		return t.CreateRecord(ctx, domain, input)
	}

	newFields, ok := technitiumFields(recordType, input.Value, input.Priority, true)
	if !ok {
		return Record{}, fmt.Errorf("technitium: 不支持的记录类型或参数解析失败")
	}
	fields := technitiumOldFields(old)
	for key, values := range newFields {
		fields[key] = values
	}
	fields.Set("domain", old.Name)
	fields.Set("zone", domain.Name)
	fields.Set("type", recordType)
	fields.Set("ttl", strconv.Itoa(ttl))
	fields.Set("comments", input.Comment)
	if !strings.EqualFold(old.Name, name) {
		fields.Set("newDomain", name)
	}
	if _, err := t.do(ctx, http.MethodPost, "/zones/records/update", fields); err != nil {
		return Record{}, err
	}
	updated := technitiumRecord{
		Name: name, Type: recordType, TTL: ttl, Comments: input.Comment,
		RData: technitiumRData(recordType, input.Value, input.Priority),
	}
	return Record{
		ID: technitiumRecordID(updated), Type: recordType, Name: name,
		Value: strings.TrimSpace(input.Value), TTL: ttl,
		Priority: input.Priority, Comment: input.Comment,
	}, nil
}

func (t *technitium) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	old, err := decodeTechnitiumRecordID(recordID)
	if err != nil {
		return err
	}
	fields := technitiumOldFields(old)
	fields.Set("domain", old.Name)
	fields.Set("zone", domain.Name)
	fields.Set("type", old.Type)
	_, err = t.do(ctx, http.MethodPost, "/zones/records/delete", fields)
	return err
}
