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

func TestJDCloudSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = body
		date := r.Header.Get("x-jdcloud-date")
		headers := map[string]string{
			"Host":                r.Host,
			"x-jdcloud-algorithm": r.Header.Get("x-jdcloud-algorithm"),
			"x-jdcloud-date":      date,
			"x-jdcloud-nonce":     r.Header.Get("x-jdcloud-nonce"),
		}
		if contentType := r.Header.Get("Content-Type"); contentType != "" {
			headers["Content-Type"] = contentType
		}
		expected := jdcloudSignature("ak", "sk", "domainservice", "cn-north-1",
			r.Method, r.URL.Path, r.URL.Query(), headers, string(body), date)
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch on %s %s", r.Method, r.URL.Path)
		}
		switch {
		case r.URL.Path == "/v2/regions/cn-north-1/domain":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": map[string]any{
					"dataList":   []map[string]any{{"id": "z1", "domainName": "example.com"}},
					"totalCount": 1,
				},
			})
		case strings.HasSuffix(r.URL.Path, "/ResourceRecord"):
			if r.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"result": map[string]any{"dataList": map[string]any{"id": "r3"}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": map[string]any{
					"dataList": []map[string]any{
						{"id": "r1", "hostRecord": "www", "type": "A", "hostValue": "1.2.3.4", "ttl": 300},
						{"id": "r2", "hostRecord": "@", "type": "MX", "hostValue": "mail.example.com", "ttl": 600, "mxPriority": 10},
					},
					"totalCount": 2,
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{}})
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	provider := &jdcloud{
		baseURL: server.URL, endpoint: host, accessKey: "ak", secretKey: "sk",
		service: "domainservice", region: "cn-north-1", client: server.Client(),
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
	if created.ID != "r3" {
		t.Fatalf("created = %+v", created)
	}
}
