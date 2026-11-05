package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSpaceshipListAndWrite(t *testing.T) {
	writes := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "key" || r.Header.Get("X-API-Secret") != "secret" {
			t.Errorf("missing credential headers")
		}
		switch {
		case r.URL.Path == "/domains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"name": "example.com"}},
				"total": 1,
			})
		case r.URL.Path == "/dns/records/example.com" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"type": "A", "name": "www.example.com", "address": "1.2.3.4", "ttl": 300},
					{"type": "MX", "name": "example.com", "exchange": "mail.example.com", "preference": 10, "ttl": 600},
				},
				"total": 2,
			})
		default:
			body, _ := io.ReadAll(r.Body)
			var payload any
			_ = json.Unmarshal(body, &payload)
			writes = append(writes, map[string]any{"method": r.Method, "payload": payload})
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()

	provider := &spaceship{
		baseURL: server.URL, apiKey: "key", apiSecret: "secret", client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "example.com" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].Priority == nil || *records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}

	priority := 5
	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mx.example.com", Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "MX|mail.example.com|mx.example.com|5" {
		t.Fatalf("created = %+v", created)
	}
	create := writes[0]["payload"].(map[string]any)
	if create["force"] != false {
		t.Fatalf("create payload = %v", create)
	}

	oldID := records[1].ID
	if _, err := provider.UpdateRecord(context.Background(), domains[0], oldID, RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mx2.example.com", Priority: &priority,
	}); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 3 || writes[1]["method"] != "DELETE" || writes[2]["method"] != "PUT" {
		t.Fatalf("rename writes = %v", writes)
	}

	if err := provider.DeleteRecord(context.Background(), domains[0], records[0].ID); err != nil {
		t.Fatal(err)
	}
	if writes[len(writes)-1]["method"] != "DELETE" {
		t.Fatalf("delete write = %v", writes[len(writes)-1])
	}
}
