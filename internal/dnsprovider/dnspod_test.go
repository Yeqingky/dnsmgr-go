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

func dnspodTestClient(serverURL, secretID, secretKey string) *tencentCloudClient {
	host := strings.TrimPrefix(serverURL, "http://")
	host = strings.TrimPrefix(host, "https://")
	return &tencentCloudClient{
		baseURL:   serverURL,
		endpoint:  host,
		secretID:  secretID,
		secretKey: secretKey,
		service:   "dnspod",
		version:   "2021-03-23",
		client:    http.DefaultClient,
	}
}

func TestDNSPodSignAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		expected := tencentCloudSignature("id", "secret", "dnspod", r.Host, r.Header.Get("X-TC-Timestamp"), string(body))
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch")
		}
		action := r.Header.Get("X-TC-Action")
		switch action {
		case "DescribeDomainList":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Response": map[string]any{
					"DomainList":      []map[string]any{{"DomainId": 1, "Name": "example.com"}},
					"DomainCountInfo": map[string]any{"DomainTotal": 1},
				},
			})
		case "DescribeRecordList":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Response": map[string]any{
					"RecordList": []map[string]any{
						{"RecordId": 1, "Name": "@", "Type": "A", "Value": "1.1.1.1", "TTL": 600, "MX": 0},
						{"RecordId": 2, "Name": "www", "Type": "MX", "Value": "mail.example.com", "TTL": 600, "MX": 10, "Remark": "mail"},
					},
					"RecordCountInfo": map[string]any{"TotalCount": 2},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Response": map[string]any{"RecordId": 3}})
		}
	}))
	defer server.Close()

	provider := &dnspod{client: dnspodTestClient(server.URL, "id", "secret")}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "1" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "example.com" ||
		records[1].Name != "www.example.com" || records[1].Priority == nil ||
		*records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}
}

func TestDNSPodWriteOperations(t *testing.T) {
	actions := map[string]map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		actions[r.Header.Get("X-TC-Action")] = payload
		if r.Header.Get("X-TC-Action") == "CreateRecord" {
			_ = json.NewEncoder(w).Encode(map[string]any{"Response": map[string]any{"RecordId": 42}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Response": map[string]any{}})
	}))
	defer server.Close()

	provider := &dnspod{client: dnspodTestClient(server.URL, "id", "secret")}
	domain := RemoteDomain{ID: "1", Name: "example.com"}
	priority := 7
	created, err := provider.CreateRecord(context.Background(), domain, RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mx.example.com", TTL: 120, Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "42" {
		t.Fatalf("created = %+v", created)
	}
	create := actions["CreateRecord"]
	if create["SubDomain"] != "mail" || create["MX"] != float64(7) || create["RecordLineId"] != "0" {
		t.Fatalf("create payload = %v", create)
	}

	if _, err := provider.UpdateRecord(context.Background(), domain, "42", RecordInput{
		Type: "A", Name: "example.com", Value: "2.2.2.2",
	}); err != nil {
		t.Fatal(err)
	}
	update := actions["ModifyRecord"]
	if update["RecordId"] != float64(42) || update["SubDomain"] != "@" {
		t.Fatalf("update payload = %v", update)
	}

	if err := provider.DeleteRecord(context.Background(), domain, "42"); err != nil {
		t.Fatal(err)
	}
	if actions["DeleteRecord"]["RecordId"] != float64(42) {
		t.Fatalf("delete payload = %v", actions["DeleteRecord"])
	}
}
