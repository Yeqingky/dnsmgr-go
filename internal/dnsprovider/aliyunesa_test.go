package dnsprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAliyunESAListAndCreate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		method := http.MethodGet
		if r.Method == http.MethodPost {
			method = http.MethodPost
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			values = r.PostForm
		}
		if values.Get("Signature") != aliyunSign(values, "secret", method) {
			t.Errorf("bad signature on %s", values.Get("Action"))
		}
		switch values.Get("Action") {
		case "ListSites":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalCount": 1,
				"Sites":      []map[string]any{{"SiteId": "site-1", "SiteName": "example.com"}},
			})
		case "ListRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalCount": 2,
				"Records": []map[string]any{
					{
						"RecordId": "r1", "RecordName": "www.example.com", "RecordType": "A/AAAA",
						"Data": map[string]any{"Value": "1.2.3.4"}, "Proxied": true, "Ttl": 300,
					},
					{
						"RecordId": "r2", "RecordName": "example.com", "RecordType": "MX",
						"Data":    map[string]any{"Value": "mail.example.com", "Priority": 10},
						"Proxied": false, "Ttl": 600, "Comment": "mail",
					},
				},
			})
		case "CreateRecord":
			var data map[string]any
			if err := json.Unmarshal([]byte(values.Get("Data")), &data); err != nil {
				t.Errorf("Data = %q: %v", values.Get("Data"), err)
			}
			if data["Value"] != "2.2.2.2" || values.Get("Proxied") != "true" ||
				values.Get("BizName") != "web" || values.Get("Type") != "A/AAAA" {
				t.Errorf("create form = %v", values)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"RecordId": "r3"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer server.Close()

	provider := &aliyunesa{
		baseURL: server.URL, accessKeyID: "id", accessKeySecret: "secret", client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "site-1" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v", records)
	}
	if records[0].Type != "A" || !records[0].Proxied {
		t.Fatalf("A record = %+v", records[0])
	}
	if records[1].Priority == nil || *records[1].Priority != 10 || records[1].Value != "mail.example.com" {
		t.Fatalf("MX record = %+v", records[1])
	}

	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "A", Name: "a.example.com", Value: "2.2.2.2", TTL: 120, Proxied: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "r3" {
		t.Fatalf("created = %+v", created)
	}
	if created.Name != "a.example.com" {
		t.Fatalf("created name = %q", created.Name)
	}
}
