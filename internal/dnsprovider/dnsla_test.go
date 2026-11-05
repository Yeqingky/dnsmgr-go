package dnsprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDNSLASignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := "Basic " + base64.StdEncoding.EncodeToString([]byte("id:secret"))
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/domainList":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"results": []map[string]any{{"id": 9, "displayDomain": "example.com."}},
					"total":   1,
				},
			})
		case "/api/recordList":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"results": []map[string]any{
						{"id": 1, "host": "www", "type": 1, "data": "1.2.3.4", "ttl": 300},
						{"id": 2, "host": "@", "type": 15, "data": "mail.example.com", "ttl": 600, "preference": 10},
					},
					"total": 2,
				},
			})
		case "/api/record":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			if r.Method == http.MethodPost {
				if payload["type"] != float64(15) || payload["preference"] != float64(5) {
					t.Errorf("create payload = %v", payload)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"id": 3}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{}})
		}
	}))
	defer server.Close()

	provider := &dnsla{
		baseURL: server.URL, apiID: "id", apiSecret: "secret", client: server.Client(),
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
	if len(records) != 2 || records[0].Type != "A" || records[1].Value != "mail.example.com" ||
		records[1].Priority == nil || *records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}

	priority := 5
	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mx.example.com", Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "3" {
		t.Fatalf("created = %+v", created)
	}
}
