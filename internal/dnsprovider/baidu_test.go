package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBaiduSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = body
		query, _ := url.ParseQuery(r.URL.RawQuery)
		headers := map[string]string{
			"Host":       r.Host,
			"x-bce-date": r.Header.Get("x-bce-date"),
		}
		if contentType := r.Header.Get("Content-Type"); contentType != "" {
			headers["Content-Type"] = contentType
		}
		date, _ := time.Parse("2006-01-02T15:04:05Z", r.Header.Get("x-bce-date"))
		expected := baiduSignature("ak", "sk", r.Method, r.URL.Path, query, headers, date)
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch on %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/v1/dns/zone":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"zones": []map[string]any{{"id": "z1", "name": "example.com."}},
			})
		case "/v1/dns/zone/example.com/record":
			if r.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": "r3"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"records": []map[string]any{
					{"id": "r1", "rr": "www", "type": "A", "value": "1.2.3.4", "ttl": 300},
					{"id": "r2", "rr": "@", "type": "MX", "value": "mail.example.com", "ttl": 600, "priority": 10, "description": "mail"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r3"})
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	provider := &baidu{
		baseURL: server.URL, endpoint: host, accessKey: "ak", secretKey: "sk", client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].Name != "example.com" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "www.example.com" ||
		records[1].Name != "example.com" || records[1].Priority == nil ||
		*records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}

	priority := 5
	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mx.example.com", Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "r3" {
		t.Fatalf("created = %+v", created)
	}
}
