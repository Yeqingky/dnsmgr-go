package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type spaceship struct {
	baseURL   string
	apiKey    string
	apiSecret string
	client    *http.Client
}

func spaceshipMeta() Meta {
	return Meta{
		Type: "spaceship",
		Name: "Spaceship",
		Fields: []Field{
			{Key: "api_key", Label: "API Key", Type: "text", Required: true},
			{Key: "api_secret", Label: "API Secret", Type: "password", Required: true, Secret: true},
		},
	}
}

func newSpaceship(config map[string]string) (Provider, error) {
	apiKey := strings.TrimSpace(config["api_key"])
	apiSecret := strings.TrimSpace(config["api_secret"])
	if apiKey == "" || apiSecret == "" {
		return nil, fmt.Errorf("spaceship: api_key and api_secret are required")
	}
	return &spaceship{
		baseURL:   "https://spaceship.dev/api/v1",
		apiKey:    apiKey,
		apiSecret: apiSecret,
		client:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (s *spaceship) request(ctx context.Context, method, path string, query url.Values, body any) (map[string]any, error) {
	target := s.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	status, data, err := sendRequest(ctx, s.client, method, target, map[string]string{
		"X-API-Key":    s.apiKey,
		"X-API-Secret": s.apiSecret,
	}, body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		var payload map[string]any
		if jsonErr := unpackJSON(data, &payload); jsonErr == nil {
			if detail := asString(payload["detail"]); detail != "" {
				return nil, fmt.Errorf("spaceship: %s", detail)
			}
		}
		return nil, fmt.Errorf("spaceship: HTTP %d", status)
	}
	if status == http.StatusNoContent || len(data) == 0 {
		return map[string]any{}, nil
	}
	var payload map[string]any
	if err := unpackJSON(data, &payload); err != nil {
		return nil, fmt.Errorf("spaceship: decode response: %w", err)
	}
	return payload, nil
}

func unpackJSON(data []byte, out any) error {
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (s *spaceship) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for skip := 0; ; skip += 100 {
		data, err := s.request(ctx, http.MethodGet, "/domains", url.Values{
			"take": {"100"},
			"skip": {strconv.Itoa(skip)},
		}, nil)
		if err != nil {
			return nil, err
		}
		items := asSlice(data["items"])
		for _, item := range items {
			row := asMap(item)
			name := asString(row["name"])
			if name == "" {
				continue
			}
			domains = append(domains, RemoteDomain{ID: name, Name: name})
		}
		total := asInt(data["total"])
		if len(items) < 100 || skip+len(items) >= total {
			break
		}
	}
	return domains, nil
}

func spaceshipAddress(row map[string]any) (string, *int) {
	recordType := asString(row["type"])
	switch recordType {
	case "MX":
		if preference := asInt(row["preference"]); preference != 0 {
			return asString(row["exchange"]), &preference
		}
		return asString(row["exchange"]), nil
	case "CNAME":
		return asString(row["cname"]), nil
	case "TXT":
		return asString(row["value"]), nil
	case "PTR":
		return asString(row["pointer"]), nil
	case "NS":
		return asString(row["nameserver"]), nil
	case "CAA":
		return fmt.Sprintf("%s %s %s",
			asString(row["flag"]), asString(row["tag"]), asString(row["value"])), nil
	case "SRV":
		return fmt.Sprintf("%s %s %s %s",
			asString(row["priority"]), asString(row["weight"]),
			asString(row["port"]), asString(row["target"])), nil
	case "ALIAS":
		return asString(row["aliasName"]), nil
	default:
		return asString(row["address"]), nil
	}
}

func spaceshipRecordID(recordType, name, address string, mx int) string {
	return recordType + "|" + name + "|" + address + "|" + strconv.Itoa(mx)
}

func (s *spaceship) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for skip := 0; ; skip += 100 {
		data, err := s.request(ctx, http.MethodGet, "/dns/records/"+domain.Name, url.Values{
			"take": {"100"},
			"skip": {strconv.Itoa(skip)},
		}, nil)
		if err != nil {
			return nil, err
		}
		items := asSlice(data["items"])
		for _, item := range items {
			row := asMap(item)
			recordType := strings.ToUpper(asString(row["type"]))
			name := asString(row["name"])
			address, priority := spaceshipAddress(row)
			mx := 0
			if priority != nil {
				mx = *priority
			}
			records = append(records, Record{
				ID:       spaceshipRecordID(recordType, name, address, mx),
				Type:     recordType,
				Name:     name,
				Value:    address,
				TTL:      asInt(row["ttl"]),
				Priority: priority,
			})
		}
		total := asInt(data["total"])
		if len(items) < 100 || skip+len(items) >= total {
			break
		}
	}
	return records, nil
}

func spaceshipItem(input RecordInput) (map[string]any, error) {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	item := map[string]any{
		"type": recordType,
		"name": strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		"ttl":  ttl,
	}
	switch recordType {
	case "MX":
		mx := 1
		if input.Priority != nil {
			mx = *input.Priority
		}
		item["exchange"] = value
		item["preference"] = mx
	case "TXT":
		item["value"] = value
	case "CNAME":
		item["cname"] = value
	case "ALIAS":
		item["aliasName"] = value
	case "NS":
		item["nameserver"] = value
	case "PTR":
		item["pointer"] = value
	case "CAA":
		parts := strings.SplitN(value, " ", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("spaceship: CAA 记录值格式应为 flags tag value")
		}
		item["flag"] = asInt(parts[0])
		item["tag"] = parts[1]
		item["value"] = strings.Trim(parts[2], `"`)
	case "SRV":
		parts := strings.Fields(value)
		if len(parts) != 4 {
			return nil, fmt.Errorf("spaceship: SRV 记录值格式应为 priority weight port target")
		}
		item["priority"] = asInt(parts[0])
		item["weight"] = asInt(parts[1])
		item["port"] = asInt(parts[2])
		item["target"] = parts[3]
	default:
		item["address"] = value
	}
	return item, nil
}

func spaceshipResult(id string, input RecordInput) Record {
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

func (s *spaceship) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	item, err := spaceshipItem(input)
	if err != nil {
		return Record{}, err
	}
	if _, err := s.request(ctx, http.MethodPut, "/dns/records/"+domain.Name, nil, map[string]any{
		"force": false,
		"items": []any{item},
	}); err != nil {
		return Record{}, err
	}
	mx := 0
	if input.Priority != nil {
		mx = *input.Priority
	}
	return spaceshipResult(spaceshipRecordID(
		strings.ToUpper(strings.TrimSpace(input.Type)),
		strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		strings.TrimSpace(input.Value), mx), input), nil
}

func spaceshipItemFromID(id string) (map[string]any, error) {
	parts := strings.SplitN(id, "|", 4)
	if len(parts) != 4 {
		return nil, fmt.Errorf("spaceship: invalid record id")
	}
	mx, _ := strconv.Atoi(parts[3])
	return spaceshipItem(RecordInput{
		Type: parts[0], Name: parts[1], Value: parts[2], TTL: 600, Priority: &mx,
	})
}

func (s *spaceship) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	item, err := spaceshipItem(input)
	if err != nil {
		return Record{}, err
	}
	newID := spaceshipRecordID(
		strings.ToUpper(strings.TrimSpace(input.Type)),
		strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		strings.TrimSpace(input.Value),
		func() int {
			if input.Priority != nil {
				return *input.Priority
			}
			return 0
		}())

	if newID != recordID {
		oldItem, err := spaceshipItemFromID(recordID)
		if err != nil {
			return Record{}, err
		}
		if _, err := s.request(ctx, http.MethodDelete, "/dns/records/"+domain.Name, nil, []any{oldItem}); err != nil {
			return Record{}, err
		}
		if _, err := s.request(ctx, http.MethodPut, "/dns/records/"+domain.Name, nil, map[string]any{
			"force": false,
			"items": []any{item},
		}); err != nil {
			return Record{}, err
		}
		return spaceshipResult(newID, input), nil
	}

	if _, err := s.request(ctx, http.MethodPut, "/dns/records/"+domain.Name, nil, map[string]any{
		"force": true,
		"items": []any{item},
	}); err != nil {
		return Record{}, err
	}
	return spaceshipResult(newID, input), nil
}

func (s *spaceship) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	item, err := spaceshipItemFromID(recordID)
	if err != nil {
		return err
	}
	_, err = s.request(ctx, http.MethodDelete, "/dns/records/"+domain.Name, nil, []any{item})
	return err
}
