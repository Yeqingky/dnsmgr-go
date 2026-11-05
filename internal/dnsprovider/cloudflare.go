package dnsprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const cloudflareBaseURL = "https://api.cloudflare.com/client/v4"

type cloudflare struct {
	token   string
	client  *http.Client
	baseURL string
}

func newCloudflare(config map[string]string) (Provider, error) {
	token := strings.TrimSpace(config["api_token"])
	if token == "" {
		return nil, fmt.Errorf("cloudflare: api_token is required")
	}
	return &cloudflare{
		token:   token,
		client:  &http.Client{Timeout: 20 * time.Second},
		baseURL: cloudflareBaseURL,
	}, nil
}

type cloudflareResponse struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo struct {
		Page       int `json:"page"`
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

func (c *cloudflare) request(ctx context.Context, method, path string, body any, out any) error {
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var envelope cloudflareResponse
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return fmt.Errorf("cloudflare: decode response: %w", err)
	}
	if !envelope.Success {
		if len(envelope.Errors) > 0 {
			return fmt.Errorf("cloudflare: %s", envelope.Errors[0].Message)
		}
		return fmt.Errorf("cloudflare: request failed with status %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(envelope.Result, out); err != nil {
			return fmt.Errorf("cloudflare: decode result: %w", err)
		}
	}
	return nil
}

type cloudflareZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *cloudflare) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	domains := []RemoteDomain{}
	for page := 1; ; page++ {
		var zones []cloudflareZone
		if err := c.request(ctx, http.MethodGet,
			fmt.Sprintf("/zones?per_page=50&page=%d", page), nil, &zones); err != nil {
			return nil, err
		}
		for _, zone := range zones {
			domains = append(domains, RemoteDomain{ID: zone.ID, Name: zone.Name})
		}
		if len(zones) < 50 {
			break
		}
	}
	return domains, nil
}

type cloudflareRecord struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Proxied  bool   `json:"proxied"`
	Priority *int   `json:"priority"`
	Comment  string `json:"comment"`
}

func toRecord(record cloudflareRecord) Record {
	return Record{
		ID:       record.ID,
		Type:     record.Type,
		Name:     record.Name,
		Value:    record.Content,
		TTL:      record.TTL,
		Proxied:  record.Proxied,
		Priority: record.Priority,
		Comment:  record.Comment,
	}
}

func (c *cloudflare) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	records := []Record{}
	for page := 1; ; page++ {
		var items []cloudflareRecord
		path := fmt.Sprintf("/zones/%s/dns_records?per_page=100&page=%d",
			url.PathEscape(domain.ID), page)
		if err := c.request(ctx, http.MethodGet, path, nil, &items); err != nil {
			return nil, err
		}
		for _, item := range items {
			records = append(records, toRecord(item))
		}
		if len(items) < 100 {
			break
		}
	}
	return records, nil
}

func recordPayload(input RecordInput) map[string]any {
	payload := map[string]any{
		"type":    strings.ToUpper(strings.TrimSpace(input.Type)),
		"name":    strings.TrimSpace(input.Name),
		"content": strings.TrimSpace(input.Value),
		"ttl":     input.TTL,
		"proxied": input.Proxied,
	}
	if payload["ttl"] == 0 {
		payload["ttl"] = 1
	}
	if input.Priority != nil {
		payload["priority"] = *input.Priority
	}
	if input.Comment != "" {
		payload["comment"] = input.Comment
	}
	return payload
}

func (c *cloudflare) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	var created cloudflareRecord
	path := fmt.Sprintf("/zones/%s/dns_records", url.PathEscape(domain.ID))
	if err := c.request(ctx, http.MethodPost, path, recordPayload(input), &created); err != nil {
		return Record{}, err
	}
	return toRecord(created), nil
}

func (c *cloudflare) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	var updated cloudflareRecord
	path := fmt.Sprintf("/zones/%s/dns_records/%s",
		url.PathEscape(domain.ID), url.PathEscape(recordID))
	if err := c.request(ctx, http.MethodPut, path, recordPayload(input), &updated); err != nil {
		return Record{}, err
	}
	return toRecord(updated), nil
}

func (c *cloudflare) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	path := fmt.Sprintf("/zones/%s/dns_records/%s",
		url.PathEscape(domain.ID), url.PathEscape(recordID))
	return c.request(ctx, http.MethodDelete, path, nil, nil)
}
