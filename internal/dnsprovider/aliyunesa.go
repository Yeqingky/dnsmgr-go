package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type aliyunesa struct {
	baseURL         string
	accessKeyID     string
	accessKeySecret string
	client          *http.Client
}

func aliyunesaMeta() Meta {
	return Meta{
		Type: "aliyunesa",
		Name: "阿里云 ESA",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "AccessKeySecret", Label: "AccessKey Secret", Type: "password", Required: true, Secret: true},
			{Key: "region", Label: "地域", Type: "text", Placeholder: "cn-hangzhou", Help: "留空使用 cn-hangzhou"},
		},
	}
}

func newAliyunESA(config map[string]string) (Provider, error) {
	accessKeyID := strings.TrimSpace(config["AccessKeyId"])
	accessKeySecret := strings.TrimSpace(config["AccessKeySecret"])
	if accessKeyID == "" || accessKeySecret == "" {
		return nil, fmt.Errorf("aliyunesa: AccessKeyId and AccessKeySecret are required")
	}
	region := strings.TrimSpace(config["region"])
	if region == "" {
		region = "cn-hangzhou"
	}
	return &aliyunesa{
		baseURL:         "https://esa." + region + ".aliyuncs.com",
		accessKeyID:     accessKeyID,
		accessKeySecret: accessKeySecret,
		client:          &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (a *aliyunesa) request(ctx context.Context, method, action string, params url.Values) (map[string]any, error) {
	return aliyunRequest(ctx, a.client, a.baseURL, "2024-09-10",
		a.accessKeyID, a.accessKeySecret, method, action, params)
}

func (a *aliyunesa) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		data, err := a.request(ctx, http.MethodGet, "ListSites", url.Values{
			"PageNumber": {strconv.Itoa(page)},
			"PageSize":   {"100"},
			"AccessType": {"NS"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["Sites"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["SiteName"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: asString(row["SiteId"]), Name: name})
		}
		if len(items) < 100 || page*100 >= asInt(data["TotalCount"]) {
			break
		}
	}
	return domains, nil
}

func aliyunesaRecordType(recordType, value string) string {
	if recordType != "A" && recordType != "AAAA" && recordType != "A/AAAA" {
		return recordType
	}
	ip := net.ParseIP(strings.TrimSpace(value))
	if ip != nil && ip.To4() != nil {
		return "A"
	}
	if ip != nil {
		return "AAAA"
	}
	return recordType
}

func aliyunesaValue(row map[string]any) string {
	data := asMap(row["Data"])
	recordType := asString(row["RecordType"])
	value := asString(data["Value"])
	switch recordType {
	case "CAA":
		return fmt.Sprintf("%s %s %s",
			asString(data["Flag"]), asString(data["Tag"]), asString(data["Value"]))
	case "SRV":
		return fmt.Sprintf("%s %s %s %s",
			asString(data["Priority"]), asString(data["Weight"]),
			asString(data["Port"]), asString(data["Value"]))
	default:
		return value
	}
}

func (a *aliyunesa) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		data, err := a.request(ctx, http.MethodGet, "ListRecords", url.Values{
			"SiteId":     {domain.ID},
			"PageNumber": {strconv.Itoa(page)},
			"PageSize":   {"100"},
		})
		if err != nil {
			return nil, err
		}
		items := asSlice(data["Records"])
		for _, item := range items {
			row := asMap(item)
			value := aliyunesaValue(row)
			recordType := aliyunesaRecordType(asString(row["RecordType"]), asString(asMap(row["Data"])["Value"]))
			var priority *int
			if parsed := asInt(asMap(row["Data"])["Priority"]); parsed != 0 {
				priority = &parsed
			}
			records = append(records, Record{
				ID:       asString(row["RecordId"]),
				Type:     recordType,
				Name:     asString(row["RecordName"]),
				Value:    value,
				TTL:      asInt(row["Ttl"]),
				Proxied:  row["Proxied"] == true,
				Priority: priority,
				Comment:  asString(row["Comment"]),
			})
		}
		if len(items) < 100 || page*100 >= asInt(data["TotalCount"]) {
			break
		}
	}
	return records, nil
}

func aliyunesaData(recordType, value string, priority *int) (string, error) {
	data := map[string]any{"Value": strings.TrimSpace(value)}
	switch recordType {
	case "CAA":
		parts := strings.SplitN(strings.TrimSpace(value), " ", 3)
		if len(parts) != 3 {
			return "", fmt.Errorf("aliyunesa: CAA 记录值格式应为 flags tag value")
		}
		data = map[string]any{
			"Flag": asInt(parts[0]), "Tag": parts[1], "Value": strings.Trim(parts[2], `"`),
		}
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) != 4 {
			return "", fmt.Errorf("aliyunesa: SRV 记录值格式应为 priority weight port target")
		}
		data = map[string]any{
			"Priority": asInt(parts[0]), "Weight": asInt(parts[1]),
			"Port": asInt(parts[2]), "Value": parts[3],
		}
	case "MX":
		mx := 1
		if priority != nil {
			mx = *priority
		}
		data["Priority"] = mx
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func aliyunesaName(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || name == "@" {
		return domainName
	}
	return name
}

func aliyunesaParams(domain RemoteDomain, input RecordInput) (url.Values, error) {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	requestType := recordType
	if recordType == "A" || recordType == "AAAA" {
		requestType = "A/AAAA"
	}
	data, err := aliyunesaData(recordType, input.Value, input.Priority)
	if err != nil {
		return nil, err
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	params := url.Values{
		"SiteId":     {domain.ID},
		"RecordName": {aliyunesaName(input.Name, domain.Name)},
		"Type":       {requestType},
		"Proxied":    {strconv.FormatBool(input.Proxied)},
		"Ttl":        {strconv.Itoa(ttl)},
		"Data":       {data},
		"Comment":    {input.Comment},
	}
	if input.Proxied {
		params.Set("BizName", "web")
	}
	return params, nil
}

func aliyunesaResult(id string, input RecordInput) Record {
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
		Proxied:  input.Proxied,
		Priority: input.Priority,
		Comment:  input.Comment,
	}
}

func (a *aliyunesa) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	params, err := aliyunesaParams(domain, input)
	if err != nil {
		return Record{}, err
	}
	data, err := a.request(ctx, http.MethodPost, "CreateRecord", params)
	if err != nil {
		return Record{}, err
	}
	return aliyunesaResult(asString(data["RecordId"]), input), nil
}

func (a *aliyunesa) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	params, err := aliyunesaParams(domain, input)
	if err != nil {
		return Record{}, err
	}
	params.Del("SiteId")
	params.Del("RecordName")
	params.Set("RecordId", recordID)
	if _, err := a.request(ctx, http.MethodPost, "UpdateRecord", params); err != nil {
		return Record{}, err
	}
	return aliyunesaResult(recordID, input), nil
}

func (a *aliyunesa) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	_, err := a.request(ctx, http.MethodPost, "DeleteRecord", url.Values{"RecordId": {recordID}})
	return err
}
