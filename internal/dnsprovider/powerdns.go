package dnsprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type powerdns struct {
	baseURL string
	apikey  string
	client  *http.Client
}

type powerdnsZone struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	RRSets []powerdnsRRSet `json:"rrsets"`
}

type powerdnsRRSet struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	TTL      int               `json:"ttl"`
	Records  []powerdnsRecord  `json:"records"`
	Comments []powerdnsComment `json:"comments"`
}

type powerdnsRecord struct {
	Content  string `json:"content"`
	Disabled bool   `json:"disabled"`
}

type powerdnsComment struct {
	Content string `json:"content"`
}

func powerDNSMeta() Meta {
	return Meta{
		Type: "powerdns",
		Name: "PowerDNS",
		Fields: []Field{
			{Key: "ip", Label: "API 地址", Type: "text", Placeholder: "127.0.0.1", Required: true},
			{Key: "port", Label: "API 端口", Type: "text", Placeholder: "8081", Required: true},
			{Key: "apikey", Label: "API Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newPowerDNS(config map[string]string) (Provider, error) {
	host := strings.TrimSpace(config["ip"])
	port := strings.TrimSpace(config["port"])
	apikey := strings.TrimSpace(config["apikey"])
	if host == "" || port == "" || apikey == "" {
		return nil, fmt.Errorf("powerdns: ip, port and apikey are required")
	}
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimSuffix(host, "/")
	return &powerdns{
		baseURL: "http://" + host + ":" + port + "/api/v1",
		apikey:  apikey,
		client:  &http.Client{Timeout: 20 * time.Second},
	}, nil
}

func (p *powerdns) do(ctx context.Context, method, path string, body any, out any) error {
	status, data, err := sendRequest(ctx, p.client, method, p.baseURL+path,
		map[string]string{"X-API-Key": p.apikey}, body)
	if err != nil {
		return err
	}
	if status >= 400 {
		var payload struct {
			Error  string   `json:"error"`
			Errors []string `json:"errors"`
		}
		if json.Unmarshal(data, &payload) == nil {
			if payload.Error != "" {
				return fmt.Errorf("powerdns: %s", payload.Error)
			}
			if len(payload.Errors) > 0 {
				return fmt.Errorf("powerdns: %s", strings.Join(payload.Errors, ", "))
			}
		}
		return fmt.Errorf("powerdns: request failed with status %d", status)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("powerdns: decode response: %w", err)
		}
	}
	return nil
}

func powerdnsFQDN(name string) string {
	return strings.TrimSuffix(name, ".") + "."
}

func (p *powerdns) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	var zones []powerdnsZone
	if err := p.do(ctx, http.MethodGet, "/servers/localhost/zones", nil, &zones); err != nil {
		return nil, err
	}
	domains := make([]RemoteDomain, 0, len(zones))
	for _, zone := range zones {
		domains = append(domains, RemoteDomain{ID: zone.ID, Name: strings.TrimSuffix(zone.Name, ".")})
	}
	return domains, nil
}

func (p *powerdns) getZone(ctx context.Context, domain RemoteDomain) (powerdnsZone, error) {
	var zone powerdnsZone
	path := "/servers/localhost/zones/" + domain.ID
	if err := p.do(ctx, http.MethodGet, path, nil, &zone); err != nil {
		return zone, err
	}
	return zone, nil
}

func powerdnsRecordID(name, recordType, content string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(name + "\x00" + recordType + "\x00" + content))
}

func decodePowerDNSRecordID(id string) (name, recordType, content string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", "", "", fmt.Errorf("powerdns: invalid record id")
	}
	parts := strings.SplitN(string(raw), "\x00", 3)
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("powerdns: invalid record id")
	}
	return parts[0], parts[1], parts[2], nil
}

func powerdnsFormatValue(recordType, value string, priority *int) string {
	value = strings.TrimSpace(value)
	switch recordType {
	case "TXT":
		if !strings.HasPrefix(value, "\"") {
			value = "\"" + value + "\""
		}
	case "CNAME", "MX", "ALIAS", "NS", "SRV":
		if !strings.HasSuffix(value, ".") {
			value += "."
		}
	}
	if recordType == "MX" {
		mx := 1
		if priority != nil {
			mx = *priority
		}
		value = strconv.Itoa(mx) + " " + value
	}
	return value
}

func (p *powerdns) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	zone, err := p.getZone(ctx, domain)
	if err != nil {
		return nil, err
	}
	records := []Record{}
	for _, rrset := range zone.RRSets {
		name := strings.TrimSuffix(rrset.Name, ".")
		comment := ""
		if len(rrset.Comments) > 0 {
			comment = rrset.Comments[0].Content
		}
		for _, item := range rrset.Records {
			value := item.Content
			var priority *int
			if rrset.Type == "MX" {
				parts := strings.SplitN(value, " ", 2)
				if len(parts) == 2 {
					if parsed, err := strconv.Atoi(parts[0]); err == nil {
						priority = &parsed
					}
					value = parts[1]
				}
			}
			records = append(records, Record{
				ID:       powerdnsRecordID(name, rrset.Type, item.Content),
				Type:     rrset.Type,
				Name:     name,
				Value:    value,
				TTL:      rrset.TTL,
				Priority: priority,
				Comment:  comment,
			})
		}
	}
	return records, nil
}

type powerdnsChange struct {
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	TTL        int               `json:"ttl,omitempty"`
	ChangeType string            `json:"changetype"`
	Records    []powerdnsRecord  `json:"records,omitempty"`
	Comments   []powerdnsComment `json:"comments,omitempty"`
}

func (p *powerdns) updateRRSets(ctx context.Context, domain RemoteDomain, changes []powerdnsChange) error {
	if len(changes) == 0 {
		return nil
	}
	payload := map[string]any{"rrsets": changes}
	return p.do(ctx, http.MethodPatch, "/servers/localhost/zones/"+domain.ID, payload, nil)
}

func (p *powerdns) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	zone, err := p.getZone(ctx, domain)
	if err != nil {
		return Record{}, err
	}
	name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	content := powerdnsFormatValue(recordType, input.Value, input.Priority)
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}

	var existing *powerdnsRRSet
	for index := range zone.RRSets {
		rrset := &zone.RRSets[index]
		if strings.EqualFold(strings.TrimSuffix(rrset.Name, "."), name) && rrset.Type == recordType {
			existing = rrset
			break
		}
	}

	records := []powerdnsRecord{}
	comments := []powerdnsComment{}
	if existing != nil {
		records = append(records, existing.Records...)
		comments = existing.Comments
	}
	for _, item := range records {
		if item.Content == content {
			return Record{}, fmt.Errorf("powerdns: 已存在相同记录")
		}
	}
	records = append(records, powerdnsRecord{Content: content})
	if input.Comment != "" {
		comments = []powerdnsComment{{Content: input.Comment}}
	}

	change := powerdnsChange{
		Name:       powerdnsFQDN(name),
		Type:       recordType,
		TTL:        ttl,
		ChangeType: "REPLACE",
		Records:    records,
		Comments:   comments,
	}
	if err := p.updateRRSets(ctx, domain, []powerdnsChange{change}); err != nil {
		return Record{}, err
	}
	return Record{
		ID:       powerdnsRecordID(name, recordType, content),
		Type:     recordType,
		Name:     name,
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
		Comment:  input.Comment,
	}, nil
}

func (p *powerdns) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	oldName, oldType, oldContent, err := decodePowerDNSRecordID(recordID)
	if err != nil {
		return Record{}, err
	}
	zone, err := p.getZone(ctx, domain)
	if err != nil {
		return Record{}, err
	}

	name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	content := powerdnsFormatValue(recordType, input.Value, input.Priority)
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}

	var oldSet *powerdnsRRSet
	var newSet *powerdnsRRSet
	for index := range zone.RRSets {
		rrset := &zone.RRSets[index]
		rrsetName := strings.TrimSuffix(rrset.Name, ".")
		if oldSet == nil && strings.EqualFold(rrsetName, oldName) && rrset.Type == oldType {
			oldSet = rrset
		}
		if strings.EqualFold(rrsetName, name) && rrset.Type == recordType {
			newSet = rrset
		}
	}
	if oldSet == nil {
		return Record{}, fmt.Errorf("powerdns: 记录不存在")
	}

	changes := []powerdnsChange{}
	oldRemaining := []powerdnsRecord{}
	for _, item := range oldSet.Records {
		if item.Content != oldContent {
			oldRemaining = append(oldRemaining, item)
		}
	}

	if oldName == name && oldType == recordType {
		oldRemaining = append(oldRemaining, powerdnsRecord{Content: content})
		changes = append(changes, powerdnsChange{
			Name: powerdnsFQDN(name), Type: recordType, TTL: ttl,
			ChangeType: "REPLACE", Records: oldRemaining,
			Comments: powerdnsComments(input.Comment, oldSet.Comments),
		})
	} else {
		if len(oldRemaining) == 0 {
			changes = append(changes, powerdnsChange{
				Name: powerdnsFQDN(oldName), Type: oldType, ChangeType: "DELETE",
			})
		} else {
			changes = append(changes, powerdnsChange{
				Name: powerdnsFQDN(oldName), Type: oldType, TTL: oldSet.TTL,
				ChangeType: "REPLACE", Records: oldRemaining, Comments: oldSet.Comments,
			})
		}
		records := []powerdnsRecord{}
		comments := []powerdnsComment{}
		if newSet != nil {
			records = append(records, newSet.Records...)
			comments = newSet.Comments
		}
		records = append(records, powerdnsRecord{Content: content})
		changes = append(changes, powerdnsChange{
			Name: powerdnsFQDN(name), Type: recordType, TTL: ttl,
			ChangeType: "REPLACE", Records: records,
			Comments: powerdnsComments(input.Comment, comments),
		})
	}

	if err := p.updateRRSets(ctx, domain, changes); err != nil {
		return Record{}, err
	}
	return Record{
		ID:       powerdnsRecordID(name, recordType, content),
		Type:     recordType,
		Name:     name,
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
		Comment:  input.Comment,
	}, nil
}

func powerdnsComments(comment string, existing []powerdnsComment) []powerdnsComment {
	if comment != "" {
		return []powerdnsComment{{Content: comment}}
	}
	return existing
}

func (p *powerdns) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	name, recordType, content, err := decodePowerDNSRecordID(recordID)
	if err != nil {
		return err
	}
	zone, err := p.getZone(ctx, domain)
	if err != nil {
		return err
	}
	var target *powerdnsRRSet
	for index := range zone.RRSets {
		rrset := &zone.RRSets[index]
		if strings.EqualFold(strings.TrimSuffix(rrset.Name, "."), name) && rrset.Type == recordType {
			target = rrset
			break
		}
	}
	if target == nil {
		return fmt.Errorf("powerdns: 记录不存在")
	}

	remaining := []powerdnsRecord{}
	found := false
	for _, item := range target.Records {
		if item.Content == content {
			found = true
			continue
		}
		remaining = append(remaining, item)
	}
	if !found {
		return fmt.Errorf("powerdns: 记录不存在")
	}

	if len(remaining) == 0 {
		return p.updateRRSets(ctx, domain, []powerdnsChange{{
			Name: powerdnsFQDN(name), Type: recordType, ChangeType: "DELETE",
		}})
	}
	return p.updateRRSets(ctx, domain, []powerdnsChange{{
		Name: powerdnsFQDN(name), Type: recordType, TTL: target.TTL,
		ChangeType: "REPLACE", Records: remaining, Comments: target.Comments,
	}})
}
