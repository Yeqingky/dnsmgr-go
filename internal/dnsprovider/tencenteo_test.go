package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTencentEOListAndWrite(t *testing.T) {
	actions := map[string]map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		action := r.Header.Get("X-TC-Action")
		actions[action] = payload
		switch action {
		case "DescribeZones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Response": map[string]any{
					"Zones": []map[string]any{{"ZoneId": "z1", "ZoneName": "example.com"}},
				},
			})
		case "DescribeDnsRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Response": map[string]any{
					"DnsRecords": []map[string]any{
						{"RecordId": "r1", "Name": "www.example.com", "Type": "A", "Content": "1.2.3.4", "TTL": 300},
						{"RecordId": "r2", "Name": "example.com", "Type": "MX", "Content": "mail.example.com", "TTL": 600, "Priority": 10},
					},
				},
			})
		case "CreateDnsRecord":
			_ = json.NewEncoder(w).Encode(map[string]any{"Response": map[string]any{"RecordId": "r3"}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Response": map[string]any{}})
		}
	}))
	defer server.Close()

	provider := &tencenteo{client: dnspodTestClient(server.URL, "id", "secret")}
	provider.client.service = "teo"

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
	if len(records) != 2 || records[1].Priority == nil || *records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}

	priority := 5
	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mx.example.com", TTL: 120, Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "r3" {
		t.Fatalf("created = %+v", created)
	}
	create := actions["CreateDnsRecord"]
	if create["Name"] != "mail.example.com" || create["Priority"] != float64(5) || create["Location"] != "Default" {
		t.Fatalf("create payload = %v", create)
	}

	if _, err := provider.UpdateRecord(context.Background(), domains[0], "r3", RecordInput{
		Type: "A", Name: "www.example.com", Value: "2.2.2.2",
	}); err != nil {
		t.Fatal(err)
	}
	if actions["ModifyDnsRecord"]["DnsRecordId"] != "r3" {
		t.Fatalf("update payload = %v", actions["ModifyDnsRecord"])
	}

	if err := provider.DeleteRecord(context.Background(), domains[0], "r3"); err != nil {
		t.Fatal(err)
	}
	ids := actions["DeleteDnsRecords"]["RecordIds"].([]any)
	if len(ids) != 1 || ids[0] != "r3" {
		t.Fatalf("delete payload = %v", actions["DeleteDnsRecords"])
	}
}
