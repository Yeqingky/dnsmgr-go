package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVolcengineSignatureAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		query := r.URL.Query()
		headers := map[string]string{
			"Host":   r.Host,
			"X-Date": r.Header.Get("X-Date"),
		}
		if contentType := r.Header.Get("Content-Type"); contentType != "" {
			headers["Content-Type"] = contentType
		}
		date, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Date"))
		expected := volcengineSignature("ak", "sk", "DNS", "cn-north-1", r.Method, query, headers, string(body), date)
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch on %s", query.Get("Action"))
		}
		switch query.Get("Action") {
		case "ListZones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Result": map[string]any{
					"Zones": []map[string]any{{"ZID": "z1", "ZoneName": "example.com"}},
					"Total": 1,
				},
			})
		case "ListRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Result": map[string]any{
					"Records": []map[string]any{
						{"RecordID": "r1", "Host": "www", "Type": "A", "Value": "1.2.3.4", "TTL": 300},
						{"RecordID": "r2", "Host": "@", "Type": "MX", "Value": "10 mail.example.com", "TTL": 600, "Remark": "mail"},
					},
					"TotalCount": 2,
				},
			})
		case "CreateRecord":
			_ = json.NewEncoder(w).Encode(map[string]any{"Result": map[string]any{"RecordID": "r3"}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Result": map[string]any{}})
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	provider := &huoshan{
		baseURL: server.URL, endpoint: host, accessKey: "ak", secretKey: "sk",
		service: "DNS", version: "2018-08-01", region: "cn-north-1", client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "z1" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].Priority == nil || *records[1].Priority != 10 ||
		records[1].Value != "mail.example.com" {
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
