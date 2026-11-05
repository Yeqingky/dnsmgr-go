package dnsprovider

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWestSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		timestamp := r.PostForm.Get("time")
		sum := md5.Sum([]byte("user" + "pass" + timestamp))
		if r.PostForm.Get("token") != hex.EncodeToString(sum[:]) {
			t.Errorf("bad token")
		}
		switch r.PostForm.Get("act") {
		case "getdomains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": 200,
				"data": map[string]any{
					"items": []map[string]any{{"domain": "example.com"}},
					"total": 1,
				},
			})
		case "getdnsrecord":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": 200,
				"data": map[string]any{
					"items": []map[string]any{
						{"id": 1, "item": "www", "type": "A", "value": "1.2.3.4", "ttl": 300},
						{"id": 2, "item": "@", "type": "MX", "value": "mail.example.com", "ttl": 600, "level": 10},
					},
					"total": 2,
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": 200,
				"data":   map[string]any{"id": 3},
			})
		}
	}))
	defer server.Close()

	provider := &west{
		baseURL: server.URL, username: "user", apiPassword: "pass", client: server.Client(),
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
