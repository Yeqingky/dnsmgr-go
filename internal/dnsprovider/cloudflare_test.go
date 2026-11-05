package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudflareListDomainsPaginates(t *testing.T) {
	var pages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		zones := []map[string]string{}
		if page == "1" {
			for index := range 50 {
				zones = append(zones, map[string]string{
					"id":   fmt.Sprintf("zone-%d", index),
					"name": fmt.Sprintf("example-%d.com", index),
				})
			}
		} else {
			zones = append(zones, map[string]string{"id": "zone-last", "name": "last.com"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": zones})
	}))
	defer server.Close()

	provider := &cloudflare{token: "test-token", client: server.Client(), baseURL: server.URL}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 51 {
		t.Fatalf("got %d domains, want 51", len(domains))
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("requested pages = %v, want [1 2]", pages)
	}
}

func TestCloudflareCreateRecordPayload(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/zones/zone-1/dns_records" {
			t.Errorf("path = %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"result": map[string]any{
				"id":       "record-1",
				"type":     "MX",
				"name":     "example.com",
				"content":  "mail.example.com",
				"ttl":      300,
				"priority": 10,
			},
		})
	}))
	defer server.Close()

	priority := 10
	provider := &cloudflare{token: "test-token", client: server.Client(), baseURL: server.URL}
	record, err := provider.CreateRecord(context.Background(),
		RemoteDomain{ID: "zone-1", Name: "example.com"},
		RecordInput{
			Type:     "mx",
			Name:     "example.com",
			Value:    "mail.example.com",
			TTL:      300,
			Priority: &priority,
		})
	if err != nil {
		t.Fatal(err)
	}
	if payload["type"] != "MX" || payload["content"] != "mail.example.com" {
		t.Fatalf("payload = %v", payload)
	}
	if payload["priority"] != float64(10) {
		t.Fatalf("priority = %v", payload["priority"])
	}
	if record.ID != "record-1" || record.Value != "mail.example.com" {
		t.Fatalf("record = %+v", record)
	}
}

func TestCloudflareErrorPropagates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"errors":  []map[string]any{{"code": 9109, "message": "Invalid access token"}},
		})
	}))
	defer server.Close()

	provider := &cloudflare{token: "bad", client: server.Client(), baseURL: server.URL}
	_, err := provider.ListDomains(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Invalid access token") {
		t.Fatalf("err = %v", err)
	}
}
