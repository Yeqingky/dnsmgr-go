package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDynv6ListAndSingleRecord(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v2/zones":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 42, "name": "example.com"},
			})
		case "/api/v2/zones/42/records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 7, "name": "www.example.com", "type": "A", "data": "1.2.3.4",
			})
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	provider := &dynv6{baseURL: server.URL + "/api/v2", token: "token", client: server.Client()}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "42" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID != "7" || records[0].Name != "www.example.com" {
		t.Fatalf("records = %+v", records)
	}
}

func TestDynv6CreateUpdateDelete(t *testing.T) {
	bodies := map[string]map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		bodies[r.Method+" "+r.URL.Path] = payload
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 99})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	provider := &dynv6{baseURL: server.URL + "/api/v2", token: "token", client: server.Client()}
	domain := RemoteDomain{ID: "42", Name: "example.com"}
	priority := 10
	created, err := provider.CreateRecord(context.Background(), domain, RecordInput{
		Type: "MX", Name: "example.com", Value: "mail.example.com", Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "99" {
		t.Fatalf("created = %+v", created)
	}
	create := bodies["POST /api/v2/zones/42/records"]
	if create["data"] != "mail.example.com." || create["priority"] != float64(10) {
		t.Fatalf("create payload = %v", create)
	}

	if _, err := provider.UpdateRecord(context.Background(), domain, "99", RecordInput{
		Type: "A", Name: "www.example.com", Value: "2.2.2.2",
	}); err != nil {
		t.Fatal(err)
	}
	update := bodies["PATCH /api/v2/zones/42/records/99"]
	if update["name"] != "www.example.com" || update["data"] != "2.2.2.2" {
		t.Fatalf("update payload = %v", update)
	}

	if err := provider.DeleteRecord(context.Background(), domain, "99"); err != nil {
		t.Fatal(err)
	}
	if _, ok := bodies["DELETE /api/v2/zones/42/records/99"]; !ok {
		t.Fatalf("delete request missing; keys = %v", keysOf(bodies))
	}
}

func keysOf(values map[string]map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}
