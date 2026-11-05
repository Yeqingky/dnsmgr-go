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
)

func TestHuaweiSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		query, _ := url.ParseQuery(r.URL.RawQuery)
		headers := map[string]string{
			"Host":         r.Host,
			"X-Sdk-Date":   r.Header.Get("X-Sdk-Date"),
			"Content-Type": r.Header.Get("Content-Type"),
		}
		if r.Header.Get("Content-Type") == "" {
			delete(headers, "Content-Type")
		}
		expected := huaweiSignature("ak", "sk", r.Method, r.URL.Path, query, headers, string(body))
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch on %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/v2/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"zones":    []map[string]any{{"id": "z1", "name": "example.com.", "record_num": 2}},
				"metadata": map[string]any{"total_count": 1},
			})
		case "/v2.1/zones/z1/recordsets":
			if r.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": "r3"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"recordsets": []map[string]any{
					{"id": "r1", "name": "www.example.com.", "zone_name": "example.com.", "type": "A", "records": []string{"1.2.3.4"}, "ttl": 300},
					{"id": "r2", "name": "example.com.", "zone_name": "example.com.", "type": "MX", "records": []string{"mail.example.com."}, "ttl": 600, "mx": 10, "description": "mail"},
				},
				"metadata": map[string]any{"total_count": 2},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r3"})
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	provider := &huawei{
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

	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "TXT", Name: "txt.example.com", Value: "hello", Comment: "note",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "r3" {
		t.Fatalf("created = %+v", created)
	}
}
