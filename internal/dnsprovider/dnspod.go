package dnsprovider

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type dnspod struct {
	client *tencentCloudClient
}

func dnspodMeta() Meta {
	return Meta{
		Type: "dnspod",
		Name: "DNSPod",
		Fields: []Field{
			{Key: "SecretId", Label: "SecretId", Type: "text", Required: true},
			{Key: "SecretKey", Label: "SecretKey", Type: "password", Required: true, Secret: true},
		},
	}
}

func newDNSPod(config map[string]string) (Provider, error) {
	secretID := strings.TrimSpace(config["SecretId"])
	secretKey := strings.TrimSpace(config["SecretKey"])
	if secretID == "" || secretKey == "" {
		return nil, fmt.Errorf("dnspod: SecretId and SecretKey are required")
	}
	return &dnspod{client: &tencentCloudClient{
		baseURL:   "https://dnspod.tencentcloudapi.com",
		endpoint:  "dnspod.tencentcloudapi.com",
		secretID:  secretID,
		secretKey: secretKey,
		service:   "dnspod",
		version:   "2021-03-23",
		client:    &http.Client{Timeout: 30 * time.Second},
	}}, nil
}

func (d *dnspod) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for offset := 0; ; offset += 100 {
		data, err := d.client.request(ctx, "DescribeDomainList", map[string]any{
			"Offset": offset,
			"Limit":  100,
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["DomainList"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["Name"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{
				ID:   asString(row["DomainId"]),
				Name: name,
			})
		}
		if len(items) < 100 {
			break
		}
	}
	return domains, nil
}

func dnspodFullName(name, domainName string) string {
	if name == "" || name == "@" {
		return domainName
	}
	return name + "." + domainName
}

func dnspodRelativeName(name, domainName string) string {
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

func (d *dnspod) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for offset := 0; ; offset += 100 {
		data, err := d.client.request(ctx, "DescribeRecordList", map[string]any{
			"Domain": domain.Name,
			"Offset": offset,
			"Limit":  100,
		})
		if err != nil {
			if strings.Contains(err.Error(), "记录列表为空") || strings.Contains(err.Error(), "No records on the list") {
				return records, nil
			}
			return nil, err
		}
		items := asSlice(data["RecordList"])
		for _, item := range items {
			row := asMap(item)
			var priority *int
			if mx := asInt(row["MX"]); mx != 0 {
				priority = &mx
			}
			records = append(records, Record{
				ID:       asString(row["RecordId"]),
				Type:     asString(row["Type"]),
				Name:     dnspodFullName(asString(row["Name"]), domain.Name),
				Value:    asString(row["Value"]),
				TTL:      asInt(row["TTL"]),
				Priority: priority,
				Comment:  asString(row["Remark"]),
			})
		}
		if len(items) < 100 {
			break
		}
	}
	return records, nil
}

func dnspodRecordParams(domain RemoteDomain, input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := map[string]any{
		"Domain":       domain.Name,
		"SubDomain":    dnspodRelativeName(input.Name, domain.Name),
		"RecordType":   recordType,
		"Value":        strings.TrimSpace(input.Value),
		"RecordLineId": "0",
		"TTL":          ttl,
	}
	if recordType == "MX" && input.Priority != nil {
		params["MX"] = *input.Priority
	}
	return params
}

func dnspodRecordResult(id string, input RecordInput) Record {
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

func (d *dnspod) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	data, err := d.client.request(ctx, "CreateRecord", dnspodRecordParams(domain, input))
	if err != nil {
		return Record{}, err
	}
	return dnspodRecordResult(asString(data["RecordId"]), input), nil
}

func (d *dnspod) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	id, err := strconv.Atoi(recordID)
	if err != nil {
		return Record{}, fmt.Errorf("dnspod: invalid record id")
	}
	params := dnspodRecordParams(domain, input)
	params["RecordId"] = id
	if _, err := d.client.request(ctx, "ModifyRecord", params); err != nil {
		return Record{}, err
	}
	return dnspodRecordResult(recordID, input), nil
}

func (d *dnspod) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	id, err := strconv.Atoi(recordID)
	if err != nil {
		return fmt.Errorf("dnspod: invalid record id")
	}
	_, err = d.client.request(ctx, "DeleteRecord", map[string]any{
		"Domain":   domain.Name,
		"RecordId": id,
	})
	return err
}
