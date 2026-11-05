package dnsprovider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type qingcloud struct {
	baseURL   string
	accessKey string
	secretKey string
	client    *http.Client
}

func qingcloudMeta() Meta {
	return Meta{
		Type: "qingcloud",
		Name: "青云 DNS",
		Fields: []Field{
			{Key: "access_key_id", Label: "Access Key ID", Type: "text", Required: true},
			{Key: "secret_access_key", Label: "Secret Access Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newQingCloud(config map[string]string) (Provider, error) {
	accessKey := strings.TrimSpace(config["access_key_id"])
	secretKey := strings.TrimSpace(config["secret_access_key"])
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("qingcloud: access_key_id and secret_access_key are required")
	}
	return &qingcloud{
		baseURL:   "http://api.routewize.com",
		accessKey: accessKey,
		secretKey: secretKey,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func qingcloudSignature(secretKey, method, date, path string, query url.Values) string {
	stringToSign := method + "\n" + date + "\n" + path
	if method == http.MethodGet && len(query) > 0 {
		stringToSign += "?" + query.Encode()
	}
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (q *qingcloud) request(ctx context.Context, method, path string, params map[string]any) (map[string]any, error) {
	query := url.Values{}
	var body string
	switch method {
	case http.MethodGet:
		for key, value := range params {
			if value != nil {
				query.Set(key, fmt.Sprint(value))
			}
		}
	case http.MethodPost, http.MethodPut, http.MethodDelete:
		if params != nil {
			raw, err := json.Marshal(params)
			if err != nil {
				return nil, err
			}
			body = string(raw)
		}
	}

	date := time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")
	signature := qingcloudSignature(q.secretKey, method, date, path, query)

	target := q.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "QC-HMAC-SHA256 "+q.accessKey+":"+signature)
	req.Header.Set("Date", date)
	if body != "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}

	resp, err := q.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload map[string]any
	if resp.StatusCode == http.StatusNoContent {
		return map[string]any{}, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("qingcloud: decode response: %w", err)
	}
	success := resp.StatusCode >= 200 && resp.StatusCode < 300
	if code, ok := payload["code"]; ok && asInt(code) != 0 {
		success = false
	}
	if message := asString(payload["message"]); message != "" {
		return nil, fmt.Errorf("qingcloud: %s", message)
	}
	if message := asString(payload["msg"]); message != "" {
		return nil, fmt.Errorf("qingcloud: %s", message)
	}
	if !success {
		return nil, fmt.Errorf("qingcloud: request failed with status %d", resp.StatusCode)
	}
	return payload, nil
}

func (q *qingcloud) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for offset := 0; ; offset += 100 {
		data, err := q.request(ctx, http.MethodGet, "/v1/user/zones", map[string]any{
			"offset": offset,
			"limit":  100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["zones"])
		for _, item := range items {
			row := asMap(item)
			zoneName := asString(row["zone_name"])
			if zoneName == "" {
				continue
			}
			domains = append(domains, RemoteDomain{
				ID:   zoneName,
				Name: strings.TrimSuffix(zoneName, "."),
			})
		}
		total := asInt(data["total_count"])
		if len(items) < 100 || offset+len(items) >= total {
			break
		}
	}
	return domains, nil
}

type qingcloudHost struct {
	DomainName  string `json:"domain_name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Count       int    `json:"count"`
}

func (q *qingcloud) listHosts(ctx context.Context, domain RemoteDomain) ([]qingcloudHost, error) {
	hosts := []qingcloudHost{}
	for offset := 0; ; offset += 100 {
		data, err := q.request(ctx, http.MethodGet, "/v1/dns/host/", map[string]any{
			"zone_name": domain.ID,
			"offset":    offset,
			"limit":     100,
		})
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(data["domains"])
		var items []qingcloudHost
		_ = json.Unmarshal(raw, &items)
		hosts = append(hosts, items...)
		total := asInt(data["total_count"])
		if len(items) < 100 || offset+len(items) >= total {
			break
		}
	}
	return hosts, nil
}

type qingcloudValueEntry struct {
	RecordValueID any    `json:"record_value_id"`
	Value         string `json:"value"`
	Status        int    `json:"status"`
}

type qingcloudGroup struct {
	Weight int                   `json:"weight"`
	Data   []qingcloudValueEntry `json:"data"`
}

type qingcloudRecordDetail struct {
	DomainRecordID any              `json:"domain_record_id"`
	DomainName     string           `json:"domain_name"`
	ZoneName       string           `json:"zone_name"`
	RDType         string           `json:"rd_type"`
	TTL            int              `json:"ttl"`
	ViewID         int              `json:"view_id"`
	Mode           int              `json:"mode"`
	Record         []qingcloudGroup `json:"record"`
}

type qingcloudHostInfo struct {
	DomainRecordID any              `json:"domain_record_id"`
	DomainName     string           `json:"domain_name"`
	ZoneName       string           `json:"zone_name"`
	RDType         string           `json:"rd_type"`
	TTL            int              `json:"ttl"`
	ViewID         int              `json:"view_id"`
	Mode           int              `json:"mode"`
	Record         []qingcloudGroup `json:"record"`
}

func (q *qingcloud) hostInfo(ctx context.Context, domain RemoteDomain, hostName string) ([]qingcloudHostInfo, error) {
	data, err := q.request(ctx, http.MethodGet, "/v1/dns/host_info/", map[string]any{
		"zone_name":   domain.ID,
		"domain_name": hostName,
	})
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(data["records"])
	var records []qingcloudHostInfo
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("qingcloud: decode host info: %w", err)
	}
	return records, nil
}

func qingcloudDisplayValue(recordType, raw string) (string, *int) {
	switch recordType {
	case "MX":
		parts := strings.SplitN(raw, " ", 2)
		if len(parts) == 2 {
			priority, _ := strconv.Atoi(parts[0])
			return parts[1], &priority
		}
		return raw, nil
	case "TXT":
		return strings.Trim(raw, `"`), nil
	default:
		return raw, nil
	}
}

func qingcloudRecordName(record qingcloudHostInfo, domain RemoteDomain) string {
	name := strings.TrimSuffix(record.DomainName, ".")
	zone := strings.TrimSuffix(record.ZoneName, ".")
	if name == "" || strings.EqualFold(name, zone) {
		return domain.Name
	}
	return name
}

func (q *qingcloud) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	hosts, err := q.listHosts(ctx, domain)
	if err != nil {
		return nil, err
	}
	records := []Record{}
	for _, host := range hosts {
		hostRecords, err := q.hostInfo(ctx, domain, qingcloudRelativeName(host.DomainName, domain.Name))
		if err != nil {
			return nil, err
		}
		for _, record := range hostRecords {
			name := qingcloudRecordName(record, domain)
			for _, group := range record.Record {
				for _, value := range group.Data {
					display, priority := qingcloudDisplayValue(record.RDType, value.Value)
					records = append(records, Record{
						ID:       fmt.Sprintf("%v_%v", record.DomainRecordID, value.RecordValueID),
						Type:     record.RDType,
						Name:     name,
						Value:    display,
						TTL:      record.TTL,
						Priority: priority,
						Comment:  host.Description,
					})
				}
			}
		}
	}
	return records, nil
}

func qingcloudRelativeName(name, domainName string) string {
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

func qingcloudEncodeRecord(groups []qingcloudGroup) string {
	raw, _ := json.Marshal(groups)
	return string(raw)
}

func qingcloudNewGroups(input RecordInput) []qingcloudGroup {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	if recordType == "MX" {
		priority := 1
		if input.Priority != nil {
			priority = *input.Priority
		}
		value = strconv.Itoa(priority) + " " + value
	} else if recordType == "TXT" && !strings.HasPrefix(value, `"`) {
		value = `"` + value + `"`
	}
	values := []qingcloudValueEntry{}
	for _, part := range strings.Split(value, ",") {
		values = append(values, qingcloudValueEntry{Value: strings.TrimSpace(part), Status: 1})
	}
	return []qingcloudGroup{{Weight: 0, Data: values}}
}

func (q *qingcloud) recordDetail(ctx context.Context, domainRecordID string) (qingcloudRecordDetail, error) {
	var detail qingcloudRecordDetail
	data, err := q.request(ctx, http.MethodGet, "/v1/dr_id/"+domainRecordID, nil)
	if err != nil {
		return detail, err
	}
	raw, _ := json.Marshal(data["data"])
	if err := json.Unmarshal(raw, &detail); err != nil {
		return detail, fmt.Errorf("qingcloud: decode record: %w", err)
	}
	return detail, nil
}

func qingcloudExistingGroups(detail qingcloudRecordDetail, replaceID, newValue string, weight int) []qingcloudGroup {
	groups := []qingcloudGroup{}
	for _, group := range detail.Record {
		values := []qingcloudValueEntry{}
		for _, value := range group.Data {
			if replaceID != "" && fmt.Sprint(value.RecordValueID) == replaceID {
				value.Value = newValue
				value.Status = 1
				group.Weight = weight
			}
			values = append(values, value)
		}
		if len(values) > 0 {
			groups = append(groups, qingcloudGroup{Weight: group.Weight, Data: values})
		}
	}
	if replaceID == "" && len(groups) == 0 {
		groups = append(groups, qingcloudGroup{Weight: weight, Data: []qingcloudValueEntry{{Value: newValue, Status: 1}}})
	}
	return groups
}

func qingcloudCreatedID(data map[string]any) string {
	return asString(data["domain_record_id"])
}

func (q *qingcloud) lookupRecordID(ctx context.Context, domain RemoteDomain, input RecordInput) string {
	records, err := q.ListRecords(ctx, domain)
	if err != nil {
		return ""
	}
	name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	for _, record := range records {
		if strings.EqualFold(record.Name, name) && record.Type == recordType && record.Value == value {
			return record.ID
		}
	}
	return ""
}

func (q *qingcloud) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	data, err := q.request(ctx, http.MethodPost, "/v1/record/", map[string]any{
		"zone_name":   domain.ID,
		"domain_name": qingcloudRelativeName(input.Name, domain.Name),
		"view_id":     0,
		"type":        recordType,
		"ttl":         ttl,
		"record":      qingcloudEncodeRecord(qingcloudNewGroups(input)),
		"mode":        1,
		"auto_merge":  2,
	})
	if err != nil {
		return Record{}, err
	}
	id := qingcloudCreatedID(data)
	if id != "" {
		if fullID := q.lookupRecordID(ctx, domain, input); fullID != "" {
			id = fullID
		}
	}
	return Record{
		ID:       id,
		Type:     recordType,
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
		Comment:  input.Comment,
	}, nil
}

func (q *qingcloud) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	parts := strings.SplitN(recordID, "_", 2)
	if len(parts) != 2 {
		return Record{}, fmt.Errorf("qingcloud: invalid record id")
	}
	detail, err := q.recordDetail(ctx, parts[0])
	if err != nil {
		return Record{}, err
	}
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	if recordType == "MX" {
		priority := 1
		if input.Priority != nil {
			priority = *input.Priority
		}
		value = strconv.Itoa(priority) + " " + value
	} else if recordType == "TXT" && !strings.HasPrefix(value, `"`) {
		value = `"` + value + `"`
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	groups := qingcloudExistingGroups(detail, parts[1], value, 0)
	if groups == nil {
		groups = []qingcloudGroup{}
	}
	if _, err := q.request(ctx, http.MethodPost, "/v1/dr_id/"+parts[0], map[string]any{
		"zone_name":   domain.ID,
		"domain_name": qingcloudRelativeName(input.Name, domain.Name),
		"view_id":     detail.ViewID,
		"type":        recordType,
		"ttl":         ttl,
		"record":      qingcloudEncodeRecord(groups),
		"mode":        detail.Mode,
	}); err != nil {
		return Record{}, err
	}
	return Record{
		ID:       recordID,
		Type:     recordType,
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
		Comment:  input.Comment,
	}, nil
}

func (q *qingcloud) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	parts := strings.SplitN(recordID, "_", 2)
	if len(parts) != 2 {
		return fmt.Errorf("qingcloud: invalid record id")
	}
	detail, err := q.recordDetail(ctx, parts[0])
	if err != nil {
		return err
	}
	groups := []qingcloudGroup{}
	for _, group := range detail.Record {
		values := []qingcloudValueEntry{}
		for _, value := range group.Data {
			if fmt.Sprint(value.RecordValueID) == parts[1] {
				continue
			}
			values = append(values, value)
		}
		if len(values) > 0 {
			groups = append(groups, qingcloudGroup{Weight: group.Weight, Data: values})
		}
	}
	if len(groups) == 0 {
		ids, _ := json.Marshal([]string{parts[0]})
		_, err := q.request(ctx, http.MethodPost, "/v1/change_record_status/", map[string]any{
			"ids":    string(ids),
			"target": "record",
			"action": "delete",
		})
		return err
	}
	if _, err := q.request(ctx, http.MethodPost, "/v1/dr_id/"+parts[0], map[string]any{
		"zone_name":   domain.ID,
		"domain_name": qingcloudRelativeName(detail.DomainName, domain.Name),
		"view_id":     detail.ViewID,
		"type":        detail.RDType,
		"ttl":         detail.TTL,
		"record":      qingcloudEncodeRecord(groups),
		"mode":        detail.Mode,
	}); err != nil {
		return err
	}
	return nil
}
