package dnsprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNameSiloListAndWrite(t *testing.T) {
	requests := map[string]map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := map[string]string{}
		for key, values := range r.URL.Query() {
			query[key] = values[0]
		}
		requests[r.URL.Path] = query
		switch r.URL.Path {
		case "/api/listDomains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"reply": map[string]any{
					"code":    300,
					"domains": []map[string]any{{"domain": "example.com"}},
					"pager":   map[string]any{"total": 1},
				},
			})
		case "/api/dnsListRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"reply": map[string]any{
					"code": 300,
					"resource_record": []map[string]any{
						{"record_id": "r1", "host": "www.example.com", "type": "A", "value": "1.2.3.4", "ttl": 300},
						{"record_id": "r2", "host": "@", "type": "MX", "value": "mail.example.com", "ttl": 600, "distance": 10},
					},
				},
			})
		case "/api/dnsAddRecord":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"reply": map[string]any{"code": 300, "record_id": "r3"},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"reply": map[string]any{"code": 300}})
		}
	}))
	defer server.Close()

	provider := &namesilo{baseURL: server.URL + "/api/", apiKey: "key", client: server.Client()}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "example.com" {
		t.Fatalf("domains = %+v", domains)
	}
	if requests["/api/listDomains"]["key"] != "key" {
		t.Fatalf("api key missing: %v", requests["/api/listDomains"])
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].Name != "example.com" ||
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
	if created.ID != "r3" {
		t.Fatalf("created = %+v", created)
	}
	add := requests["/api/dnsAddRecord"]
	if add["rrhost"] != "mail" || add["rrdistance"] != "5" {
		t.Fatalf("add query = %v", add)
	}

	if _, err := provider.UpdateRecord(context.Background(), domains[0], "r3", RecordInput{
		Type: "A", Name: "example.com", Value: "2.2.2.2",
	}); err != nil {
		t.Fatal(err)
	}
	if requests["/api/dnsUpdateRecord"]["rrid"] != "r3" {
		t.Fatalf("update query = %v", requests["/api/dnsUpdateRecord"])
	}

	if err := provider.DeleteRecord(context.Background(), domains[0], "r3"); err != nil {
		t.Fatal(err)
	}
	if requests["/api/dnsDeleteRecord"]["rrid"] != "r3" {
		t.Fatalf("delete query = %v", requests["/api/dnsDeleteRecord"])
	}
}
