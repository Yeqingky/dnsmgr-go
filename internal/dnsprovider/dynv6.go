package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type dynv6 struct {
	baseURL string
	token   string
	client  *http.Client
}

func dynv6Meta() Meta {
	return Meta{
		Type: "dynv6",
		Name: "dynv6",
		Fields: []Field{
			{Key: "token", Label: "API Token", Type: "password", Required: true, Secret: true},
		},
	}
}

func newDynv6(config map[string]string) (Provider, error) {
	token := strings.TrimSpace(config["token"])
	if token == "" {
		return nil, fmt.Errorf("dynv6: token is required")
	}
	return &dynv6{
		baseURL: "https://dynv6.com/api/v2",
		token:   token,
		client:  &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (d *dynv6) do(ctx context.Context, method, path string, body any, out any) error {
	status, data, err := sendRequest(ctx, d.client, method, d.baseURL+path,
		map[string]string{"Authorization": "Bearer " + d.token}, body)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent {
		return nil
	}
	if status >= 400 {
		var payload struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &payload) == nil {
			if payload.Error != "" {
				return fmt.Errorf("dynv6: %s", payload.Error)
			}
			if payload.Message != "" {
				return fmt.Errorf("dynv6: %s", payload.Message)
			}
		}
		return fmt.Errorf("dynv6: HTTP %d", status)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("dynv6: decode response: %w", err)
		}
	}
	return nil
}

type dynv6Zone struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (d *dynv6) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	var zones []dynv6Zone
	if err := d.do(ctx, http.MethodGet, "/zones", nil, &zones); err != nil {
		return nil, err
	}
	domains := make([]RemoteDomain, 0, len(zones))
	for _, zone := range zones {
		if zone.Name == "" {
			continue
		}
		domains = append(domains, RemoteDomain{ID: strconv.FormatInt(zone.ID, 10), Name: zone.Name})
	}
	return domains, nil
}

type dynv6Record struct {
	ID       any    `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Data     string `json:"data"`
	Priority *int   `json:"priority"`
}

func (d *dynv6) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	status, data, err := sendRequest(ctx, d.client, http.MethodGet,
		d.baseURL+"/zones/"+domain.ID+"/records",
		map[string]string{"Authorization": "Bearer " + d.token}, nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("dynv6: HTTP %d", status)
	}

	var items []dynv6Record
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "{") {
		var single dynv6Record
		if err := json.Unmarshal(data, &single); err != nil {
			return nil, fmt.Errorf("dynv6: decode response: %w", err)
		}
		items = []dynv6Record{single}
	} else if trimmed != "" && trimmed != "[]" {
		if err := json.Unmarshal(data, &items); err != nil {
			return nil, fmt.Errorf("dynv6: decode response: %w", err)
		}
	}

	records := make([]Record, 0, len(items))
	for _, item := range items {
		name := item.Name
		if name == "" || strings.EqualFold(name, domain.Name) {
			name = domain.Name
		}
		records = append(records, Record{
			ID:       fmt.Sprint(item.ID),
			Type:     strings.ToUpper(item.Type),
			Name:     name,
			Value:    item.Data,
			TTL:      600,
			Priority: item.Priority,
		})
	}
	return records, nil
}

func dynv6Value(recordType, value string) string {
	value = strings.TrimSpace(value)
	if (recordType == "CNAME" || recordType == "MX") &&
		strings.Contains(value, ".") && !strings.HasSuffix(value, ".") {
		value += "."
	}
	return value
}

func dynv6Payload(input RecordInput) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	payload := map[string]any{
		"name": strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		"type": recordType,
		"data": dynv6Value(recordType, input.Value),
	}
	if recordType == "MX" {
		priority := 1
		if input.Priority != nil {
			priority = *input.Priority
		}
		payload["priority"] = priority
	}
	return payload
}

func (d *dynv6) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	var created dynv6Record
	if err := d.do(ctx, http.MethodPost, "/zones/"+domain.ID+"/records", dynv6Payload(input), &created); err != nil {
		return Record{}, err
	}
	id := fmt.Sprint(created.ID)
	if created.ID == nil {
		id = ""
	}
	return Record{
		ID:       id,
		Type:     strings.ToUpper(strings.TrimSpace(input.Type)),
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      600,
		Priority: input.Priority,
	}, nil
}

func (d *dynv6) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	if err := d.do(ctx, http.MethodPatch, "/zones/"+domain.ID+"/records/"+recordID, dynv6Payload(input), nil); err != nil {
		return Record{}, err
	}
	return Record{
		ID:       recordID,
		Type:     strings.ToUpper(strings.TrimSpace(input.Type)),
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      600,
		Priority: input.Priority,
	}, nil
}

func (d *dynv6) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	return d.do(ctx, http.MethodDelete, "/zones/"+domain.ID+"/records/"+recordID, nil, nil)
}
