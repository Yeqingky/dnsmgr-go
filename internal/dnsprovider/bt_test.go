package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBTJSONEncode(t *testing.T) {
	encoded, err := phpJSONEncode(map[string]any{"value": "a/b", "note": "中文"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(encoded, `a\/b`) {
		t.Fatalf("slash not escaped: %s", encoded)
	}
	if !strings.Contains(encoded, `\u4e2d\u6587`) {
		t.Fatalf("unicode not escaped: %s", encoded)
	}
}

func TestBTSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		timestamp := r.Header.Get("X-Timestamp")
		expected := btSignature("100", timestamp, r.URL.Path, string(body), "secret")
		if r.Header.Get("X-Signature") != expected {
			t.Errorf("signature mismatch on %s", r.URL.Path)
		}
		if r.Header.Get("X-Account-ID") != "100" || r.Header.Get("X-Access-Key") != "key" {
			t.Errorf("missing credential headers")
		}
		switch r.URL.Path {
		case "/api/v1/dns/manage/list_domains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"data": []map[string]any{
						{"local_id": 7, "domain_type": 1, "full_domain": "example.com"},
					},
					"total": 1,
				},
			})
		case "/api/v1/dns/record/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"data": []map[string]any{
						{"record_id": "r1", "record": "www", "type": "A", "value": "1.2.3.4", "TTL": 300},
						{"record_id": "r2", "record": "@", "type": "MX", "value": "mail.example.com", "TTL": 600, "MX": 10, "remark": "mail"},
					},
					"count": 2,
				},
			})
		case "/api/v1/dns/record/create":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
		}
	}))
	defer server.Close()

	provider := &bt{
		baseURL: server.URL, accountID: "100", accessKey: "key", secretKey: "secret",
		client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "7|1" {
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
	if created.ID != "" {
		t.Fatalf("created id should be empty when lookup finds nothing: %+v", created)
	}
	if err := provider.DeleteRecord(context.Background(), domains[0], "r1"); err != nil {
		t.Fatal(err)
	}
}
