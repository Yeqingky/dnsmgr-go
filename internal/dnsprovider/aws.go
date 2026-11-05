package dnsprovider

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type aws struct {
	baseURL   string
	endpoint  string
	accessKey string
	secretKey string
	region    string
	service   string
	version   string
	client    *http.Client
}

func awsMeta() Meta {
	return Meta{
		Type: "aws",
		Name: "AWS Route 53",
		Fields: []Field{
			{Key: "AccessKeyId", Label: "AccessKey ID", Type: "text", Required: true},
			{Key: "SecretAccessKey", Label: "Secret Access Key", Type: "password", Required: true, Secret: true},
		},
	}
}

func newAWS(config map[string]string) (Provider, error) {
	accessKey := strings.TrimSpace(config["AccessKeyId"])
	secretKey := strings.TrimSpace(config["SecretAccessKey"])
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("aws: AccessKeyId and SecretAccessKey are required")
	}
	endpoint := "route53.amazonaws.com"
	return &aws{
		baseURL:   "https://" + endpoint,
		endpoint:  endpoint,
		accessKey: accessKey,
		secretKey: secretKey,
		region:    "us-east-1",
		service:   "route53",
		version:   "2013-04-01",
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func awsCanonicalURI(path string) string {
	if path == "" {
		return "/"
	}
	parts := strings.Split(path, "/")
	for index, part := range parts {
		parts[index] = aliyunPercentEncode(part)
	}
	return strings.Join(parts, "/")
}

func awsSignature(accessKey, secretKey, region, service, method, path string,
	query url.Values, headers map[string]string, body []byte, timestamp time.Time) string {
	lowered := map[string]string{}
	for key, value := range headers {
		lowered[strings.ToLower(key)] = strings.TrimSpace(value)
	}
	keys := make([]string, 0, len(lowered))
	for key := range lowered {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var canonicalHeaders strings.Builder
	for _, key := range keys {
		canonicalHeaders.WriteString(key)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(lowered[key])
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	canonicalRequest := method + "\n" +
		awsCanonicalURI(path) + "\n" +
		baiduCanonicalQuery(query) + "\n" +
		canonicalHeaders.String() + "\n" +
		signedHeaders + "\n" +
		sha256Hex(body)

	date := timestamp.UTC().Format("20060102T150405Z")
	shortDate := date[:8]
	scope := shortDate + "/" + region + "/" + service + "/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + date + "\n" + scope + "\n" +
		sha256Hex([]byte(canonicalRequest))

	kDate := hmacSHA256([]byte("AWS4"+secretKey), shortDate)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	return "AWS4-HMAC-SHA256 Credential=" + accessKey + "/" + scope +
		", SignedHeaders=" + signedHeaders +
		", Signature=" + signature
}

func (a *aws) request(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, error) {
	now := time.Now().UTC()
	headers := map[string]string{
		"Host":       a.endpoint,
		"X-Amz-Date": now.Format("20060102T150405Z"),
	}
	if len(body) > 0 {
		headers["Content-Type"] = "application/xml"
	}
	authorization := awsSignature(a.accessKey, a.secretKey, a.region, a.service,
		method, path, query, headers, body, now)

	target := a.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Host = a.endpoint
	for key, value := range headers {
		if key == "Host" {
			continue
		}
		req.Header.Set(key, value)
	}
	req.Header.Set("Authorization", authorization)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiError struct {
			Error struct {
				Message string `xml:"Message"`
			} `xml:"Error"`
			Messages struct {
				Message []string `xml:"Message"`
			} `xml:"Messages"`
		}
		if xml.Unmarshal(raw, &apiError) == nil {
			if apiError.Error.Message != "" {
				return nil, fmt.Errorf("aws: %s", apiError.Error.Message)
			}
			if len(apiError.Messages.Message) > 0 {
				return nil, fmt.Errorf("aws: %s", strings.Join(apiError.Messages.Message, "; "))
			}
		}
		return nil, fmt.Errorf("aws: HTTP Code: %d", resp.StatusCode)
	}
	return raw, nil
}

type awsZoneXML struct {
	ID   string `xml:"Id"`
	Name string `xml:"Name"`
}

type awsValueXML struct {
	Value string `xml:"Value"`
}

type awsRRSetXML struct {
	Name          string        `xml:"Name"`
	Type          string        `xml:"Type"`
	TTL           int           `xml:"TTL"`
	Records       []awsValueXML `xml:"ResourceRecords>ResourceRecord"`
	AliasTarget   *struct{}     `xml:"AliasTarget"`
	SetIdentifier string        `xml:"SetIdentifier"`
}

func awsZoneID(value string) string {
	return strings.TrimPrefix(value, "/hostedzone/")
}

func (a *aws) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	marker := ""
	for {
		query := url.Values{"maxitems": {"100"}}
		if marker != "" {
			query.Set("marker", marker)
		}
		raw, err := a.request(ctx, http.MethodGet, "/"+a.version+"/hostedzone", query, nil)
		if err != nil {
			return nil, err
		}
		var payload struct {
			Zones       []awsZoneXML `xml:"HostedZones>HostedZone"`
			IsTruncated bool         `xml:"IsTruncated"`
			NextMarker  string       `xml:"NextMarker"`
		}
		if err := xml.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("aws: decode response: %w", err)
		}
		for _, zone := range payload.Zones {
			name := strings.TrimSuffix(zone.Name, ".")
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: awsZoneID(zone.ID), Name: name})
		}
		if !payload.IsTruncated || payload.NextMarker == "" {
			break
		}
		marker = payload.NextMarker
	}
	return domains, nil
}

func awsFullName(relative, domainName string) string {
	if relative == "" || relative == "@" {
		return domainName
	}
	return relative + "." + domainName
}

func awsRelativeName(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	domainName = strings.TrimSuffix(strings.TrimSpace(domainName), ".")
	if name == "" || name == "@" || strings.EqualFold(name, domainName) {
		return "@"
	}
	suffix := "." + domainName
	if strings.HasSuffix(strings.ToLower(name), strings.ToLower(suffix)) {
		return name[:len(name)-len(suffix)]
	}
	return name
}

func awsFQDN(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || name == "@" {
		return strings.TrimSuffix(domainName, ".") + "."
	}
	return name + "."
}

func awsFormatValue(recordType, value string, priority *int) string {
	value = strings.TrimSpace(value)
	switch recordType {
	case "TXT":
		if value == "" || !strings.HasPrefix(value, `"`) {
			value = `"` + value + `"`
		}
		return value
	case "MX":
		mx := 1
		if priority != nil {
			mx = *priority
		}
		return strconv.Itoa(mx) + " " + strings.TrimSuffix(value, ".") + "."
	case "CNAME", "NS", "PTR":
		return strings.TrimSuffix(value, ".") + "."
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) >= 4 {
			parts[3] = strings.TrimSuffix(parts[3], ".") + "."
			return strings.Join(parts, " ")
		}
	}
	return value
}

func awsParseValue(recordType, raw string) (string, *int) {
	switch recordType {
	case "TXT":
		if strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) &&
			!strings.Contains(raw, `" "`) {
			return strings.ReplaceAll(raw[1:len(raw)-1], `\"`, `"`), nil
		}
		return raw, nil
	case "MX":
		parts := strings.SplitN(raw, " ", 2)
		priority := 1
		if parsed, err := strconv.Atoi(parts[0]); err == nil {
			priority = parsed
		}
		value := ""
		if len(parts) > 1 {
			value = strings.TrimSuffix(parts[1], ".")
		}
		return value, &priority
	case "CNAME", "NS", "PTR":
		return strings.TrimSuffix(raw, "."), nil
	case "SRV":
		parts := strings.Fields(raw)
		if len(parts) >= 4 {
			parts[3] = strings.TrimSuffix(parts[3], ".")
			return strings.Join(parts, " "), nil
		}
	}
	return raw, nil
}

func awsRecordID(relativeName, recordType, raw string) string {
	payload := relativeName + "\x1e" + recordType + "\x1e" + raw
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func decodeAWSRecordID(id string) (string, string, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", "", "", fmt.Errorf("aws: invalid record id")
	}
	parts := strings.SplitN(string(raw), "\x1e", 3)
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("aws: invalid record id")
	}
	return parts[0], parts[1], parts[2], nil
}

func (a *aws) listRRSets(ctx context.Context, domain RemoteDomain, query url.Values) ([]awsRRSetXML, error) {
	sets := []awsRRSetXML{}
	for {
		raw, err := a.request(ctx, http.MethodGet, "/"+a.version+"/hostedzone/"+domain.ID+"/rrset", query, nil)
		if err != nil {
			return nil, err
		}
		var payload struct {
			Sets           []awsRRSetXML `xml:"ResourceRecordSets>ResourceRecordSet"`
			IsTruncated    bool          `xml:"IsTruncated"`
			NextRecordName string        `xml:"NextRecordName"`
			NextRecordType string        `xml:"NextRecordType"`
			NextIdentifier string        `xml:"NextRecordIdentifier"`
		}
		if err := xml.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("aws: decode response: %w", err)
		}
		sets = append(sets, payload.Sets...)
		if !payload.IsTruncated || payload.NextRecordName == "" {
			break
		}
		query.Set("name", payload.NextRecordName)
		query.Set("type", payload.NextRecordType)
		if payload.NextIdentifier != "" {
			query.Set("identifier", payload.NextIdentifier)
		}
	}
	return sets, nil
}

func (a *aws) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	sets, err := a.listRRSets(ctx, domain, url.Values{"maxitems": {"300"}})
	if err != nil {
		return nil, err
	}
	records := []Record{}
	for _, set := range sets {
		if set.AliasTarget != nil || set.SetIdentifier != "" || set.Type == "SOA" {
			continue
		}
		fullName := strings.TrimSuffix(set.Name, ".")
		relative := awsRelativeName(fullName, domain.Name)
		ttl := set.TTL
		if ttl == 0 {
			ttl = 300
		}
		for _, item := range set.Records {
			value, priority := awsParseValue(set.Type, item.Value)
			records = append(records, Record{
				ID:       awsRecordID(relative, set.Type, item.Value),
				Type:     set.Type,
				Name:     awsFullName(relative, domain.Name),
				Value:    value,
				TTL:      ttl,
				Priority: priority,
			})
		}
	}
	return records, nil
}

type awsChangeRequestXML struct {
	XMLName xml.Name          `xml:"ChangeResourceRecordSetsRequest"`
	XMLNS   string            `xml:"xmlns,attr"`
	Batch   awsChangeBatchXML `xml:"ChangeBatch"`
}

type awsChangeBatchXML struct {
	Changes []awsChangeXML `xml:"Changes>Change"`
}

type awsChangeXML struct {
	Action string    `xml:"Action"`
	Set    awsSetXML `xml:"ResourceRecordSet"`
}

type awsSetXML struct {
	Name    string        `xml:"Name"`
	Type    string        `xml:"Type"`
	TTL     int           `xml:"TTL"`
	Records []awsValueXML `xml:"ResourceRecords>ResourceRecord"`
}

func (a *aws) change(ctx context.Context, domain RemoteDomain, action string, set awsSetXML) error {
	payload := awsChangeRequestXML{
		XMLNS: "https://route53.amazonaws.com/doc/2013-04-01/",
		Batch: awsChangeBatchXML{Changes: []awsChangeXML{{Action: action, Set: set}}},
	}
	body, err := xml.Marshal(payload)
	if err != nil {
		return err
	}
	body = append([]byte(`<?xml version="1.0" encoding="UTF-8"?>`), body...)
	_, err = a.request(ctx, http.MethodPost,
		"/"+a.version+"/hostedzone/"+domain.ID+"/rrset", nil, body)
	return err
}

func (a *aws) findSet(sets []awsRRSetXML, fqdn, recordType string) *awsRRSetXML {
	for index := range sets {
		set := &sets[index]
		if strings.EqualFold(strings.TrimSuffix(set.Name, "."), strings.TrimSuffix(fqdn, ".")) &&
			set.Type == recordType && set.AliasTarget == nil && set.SetIdentifier == "" {
			return set
		}
	}
	return nil
}

func awsResult(id string, input RecordInput) Record {
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 300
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

func (a *aws) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	fqdn := awsFQDN(input.Name, domain.Name)
	raw := awsFormatValue(recordType, input.Value, input.Priority)
	relative := awsRelativeName(input.Name, domain.Name)

	sets, err := a.listRRSets(ctx, domain, url.Values{
		"maxitems": {"1"},
		"name":     {fqdn},
		"type":     {recordType},
	})
	if err != nil {
		return Record{}, err
	}

	values := []awsValueXML{}
	ttl := input.TTL
	existing := a.findSet(sets, fqdn, recordType)
	if existing != nil {
		for _, item := range existing.Records {
			if item.Value == raw {
				return Record{}, fmt.Errorf("aws: 已存在相同记录")
			}
			values = append(values, item)
		}
		if ttl == 0 {
			ttl = existing.TTL
		}
	}
	if ttl == 0 {
		ttl = 300
	}
	values = append(values, awsValueXML{Value: raw})

	if err := a.change(ctx, domain, "UPSERT", awsSetXML{
		Name: fqdn, Type: recordType, TTL: ttl, Records: values,
	}); err != nil {
		return Record{}, err
	}
	return awsResult(awsRecordID(relative, recordType, raw), input), nil
}

func (a *aws) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	oldName, oldType, oldRaw, err := decodeAWSRecordID(recordID)
	if err != nil {
		return Record{}, err
	}
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	fqdn := awsFQDN(input.Name, domain.Name)
	raw := awsFormatValue(recordType, input.Value, input.Priority)
	relative := awsRelativeName(input.Name, domain.Name)

	if awsFQDN(oldName, domain.Name) != fqdn || oldType != recordType {
		if err := a.DeleteRecord(ctx, domain, recordID); err != nil {
			return Record{}, err
		}
		return a.CreateRecord(ctx, domain, input)
	}

	sets, err := a.listRRSets(ctx, domain, url.Values{
		"maxitems": {"1"},
		"name":     {fqdn},
		"type":     {recordType},
	})
	if err != nil {
		return Record{}, err
	}
	existing := a.findSet(sets, fqdn, recordType)
	if existing == nil {
		return Record{}, fmt.Errorf("aws: 记录不存在")
	}
	ttl := input.TTL
	if ttl == 0 {
		ttl = existing.TTL
	}
	if ttl == 0 {
		ttl = 300
	}
	values := []awsValueXML{}
	replaced := false
	for _, item := range existing.Records {
		if item.Value == oldRaw {
			values = append(values, awsValueXML{Value: raw})
			replaced = true
			continue
		}
		values = append(values, item)
	}
	if !replaced {
		values = append(values, awsValueXML{Value: raw})
	}
	if err := a.change(ctx, domain, "UPSERT", awsSetXML{
		Name: fqdn, Type: recordType, TTL: ttl, Records: values,
	}); err != nil {
		return Record{}, err
	}
	return awsResult(awsRecordID(relative, recordType, raw), input), nil
}

func (a *aws) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	name, recordType, oldRaw, err := decodeAWSRecordID(recordID)
	if err != nil {
		return err
	}
	fqdn := awsFQDN(name, domain.Name)
	sets, err := a.listRRSets(ctx, domain, url.Values{
		"maxitems": {"1"},
		"name":     {fqdn},
		"type":     {recordType},
	})
	if err != nil {
		return err
	}
	existing := a.findSet(sets, fqdn, recordType)
	if existing == nil {
		return fmt.Errorf("aws: 记录不存在")
	}
	values := []awsValueXML{}
	found := false
	for _, item := range existing.Records {
		if item.Value == oldRaw {
			found = true
			continue
		}
		values = append(values, item)
	}
	if !found {
		return fmt.Errorf("aws: 记录不存在")
	}
	ttl := existing.TTL
	if ttl == 0 {
		ttl = 300
	}
	if len(values) == 0 {
		return a.change(ctx, domain, "DELETE", awsSetXML{
			Name: fqdn, Type: recordType, TTL: ttl, Records: existing.Records,
		})
	}
	return a.change(ctx, domain, "UPSERT", awsSetXML{
		Name: fqdn, Type: recordType, TTL: ttl, Records: values,
	})
}
