package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQingCloudSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = body
		date := r.Header.Get("Date")
		query := r.URL.Query()
		expected := "QC-HMAC-SHA256 ak:" + qingcloudSignature("sk", r.Method, date, r.URL.Path, query)
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch on %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/v1/user/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"zones":       []map[string]any{{"zone_name": "example.com."}},
				"total_count": 1,
			})
		case "/v1/dns/host/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"domains": []map[string]any{
					{"domain_name": "www.example.com.", "description": "web", "status": "enabled"},
				},
				"total_count": 1,
			})
		case "/v1/dns/host_info/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"records": []map[string]any{
					{
						"domain_record_id": 11, "domain_name": "www.example.com.",
						"zone_name": "example.com.", "rd_type": "A", "ttl": 300, "view_id": 0, "mode": 1,
						"record": []map[string]any{
							{"weight": 0, "data": []map[string]any{
								{"record_value_id": 22, "value": "1.2.3.4", "status": 1},
							}},
						},
					},
				},
			})
		case "/v1/dr_id/11":
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"domain_record_id": 11, "domain_name": "www.example.com.",
						"zone_name": "example.com.", "rd_type": "A", "ttl": 300, "view_id": 0, "mode": 1,
						"record": []map[string]any{
							{"weight": 0, "data": []map[string]any{
								{"record_value_id": 22, "value": "1.2.3.4", "status": 1},
							}},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "domain_record_id": 55})
		}
	}))
	defer server.Close()

	provider := &qingcloud{
		baseURL: server.URL, accessKey: "ak", secretKey: "sk", client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "example.com." {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID != "11_22" ||
		records[0].Name != "www.example.com" || records[0].Comment != "web" {
		t.Fatalf("records = %+v", records)
	}

	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "A", Name: "api.example.com", Value: "2.2.2.2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "55" {
		t.Fatalf("created = %+v", created)
	}

	if _, err := provider.UpdateRecord(context.Background(), domains[0], "11_22", RecordInput{
		Type: "A", Name: "www.example.com", Value: "3.3.3.3",
	}); err != nil {
		t.Fatal(err)
	}

	if err := provider.DeleteRecord(context.Background(), domains[0], "11_22"); err != nil {
		t.Fatal(err)
	}
}
