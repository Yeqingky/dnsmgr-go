package dnsprovider

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type tencenteo struct {
	client *tencentCloudClient
}

func tencentEOMeta() Meta {
	return Meta{
		Type: "tencenteo",
		Name: "腾讯云 EdgeOne",
		Fields: []Field{
			{Key: "SecretId", Label: "SecretId", Type: "text", Required: true},
			{Key: "SecretKey", Label: "SecretKey", Type: "password", Required: true, Secret: true},
			{Key: "site_type", Label: "站点类型", Type: "text", Placeholder: "cn 或 intl", Help: "留空使用中国站"},
		},
	}
}

func newTencentEO(config map[string]string) (Provider, error) {
	secretID := strings.TrimSpace(config["SecretId"])
	secretKey := strings.TrimSpace(config["SecretKey"])
	if secretID == "" || secretKey == "" {
		return nil, fmt.Errorf("tencenteo: SecretId and SecretKey are required")
	}
	endpoint := "teo.tencentcloudapi.com"
	if strings.EqualFold(strings.TrimSpace(config["site_type"]), "intl") {
		endpoint = "teo.intl.tencentcloudapi.com"
	}
	return &tencenteo{client: &tencentCloudClient{
		baseURL:   "https://" + endpoint,
		endpoint:  endpoint,
		secretID:  secretID,
		secretKey: secretKey,
		service:   "teo",
		version:   "2022-09-01",
		client:    &http.Client{Timeout: 30 * time.Second},
	}}, nil
}

func (t *tencenteo) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for offset := 0; ; offset += 100 {
		data, err := t.client.request(ctx, "DescribeZones", map[string]any{
			"Offset": offset,
			"Limit":  100,
			"Filters": []any{
				map[string]any{"Name": "zone-type", "Values": []string{"full"}},
			},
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
			domains = append(domains, RemoteDomain{ID: asString(row["ZoneId"]), Name: name})
		}
		if len(items) < 100 {
			break
		}
	}
	return domains, nil
}

func (t *tencenteo) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for offset := 0; ; offset += 100 {
		data, err := t.client.request(ctx, "DescribeDnsRecords", map[string]any{
			"ZoneId":  domain.ID,
			"Offset":  offset,
			"Limit":   100,
			"Filters": []any{},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["DnsRecords"])
		for _, item := range items {
			row := asMap(item)
			var priority *int
			if value := asInt(row["Priority"]); value != 0 {
				priority = &value
			}
			records = append(records, Record{
				ID:       asString(row["RecordId"]),
				Type:     asString(row["Type"]),
				Name:     asString(row["Name"]),
				Value:    asString(row["Content"]),
				TTL:      asInt(row["TTL"]),
				Priority: priority,
			})
		}
		if len(items) < 100 {
			break
		}
	}
	return records, nil
}

func tencentEOParams(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	name := strings.TrimSuffix(strings.TrimSpace(input.Name), ".")
	if name == "" || name == "@" {
		name = domain.Name
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := map[string]any{
		"ZoneId":   domain.ID,
		"Name":     name,
		"Type":     recordType,
		"Content":  strings.TrimSpace(input.Value),
		"Location": "Default",
		"TTL":      ttl,
		"Weight":   -1,
	}
	if recordType == "MX" && input.Priority != nil {
		params["Priority"] = *input.Priority
	}
	return params
}

func tencentEOResult(id string, input RecordInput) Record {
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

func (t *tencenteo) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := t.client.request(ctx, "CreateDnsRecord", tencentEOParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	return tencentEOResult(asString(data["RecordId"]), input), nil
}

func (t *tencenteo) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params := tencentEOParams(domain, input)
	params["DnsRecordId"] = recordID
	if _, err := t.client.request(ctx, "ModifyDnsRecord", params); err != nil {
		return Record{}, err
	}
	return tencentEOResult(recordID, input), nil
}

func (t *tencenteo) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := t.client.request(ctx, "DeleteDnsRecords", map[string]any{
		"ZoneId":    domain.ID,
		"RecordIds": []string{recordID},
	})
	return err
}
