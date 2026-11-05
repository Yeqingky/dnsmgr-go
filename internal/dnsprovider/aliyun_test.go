package dnsprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAliyunSignatureAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		signature := r.PostForm.Get("Signature")
		expected := aliyunSign(r.PostForm, "secret", http.MethodPost)
		if signature != expected {
			t.Errorf("signature = %q, want %q", signature, expected)
		}
		switch r.PostForm.Get("Action") {
		case "DescribeDomains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalCount": 1,
				"Domains": map[string]any{
					"Domain": []map[string]any{{"DomainId": "d1", "DomainName": "example.com"}},
				},
			})
		case "DescribeDomainRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"TotalCount": 2,
				"DomainRecords": map[string]any{
					"Record": []map[string]any{
						{"RecordId": "r1", "RR": "@", "Type": "A", "Value": "1.1.1.1", "TTL": 600},
						{"RecordId": "r2", "RR": "www", "Type": "MX", "Value": "mail.example.com", "TTL": 600, "Priority": 10, "Remark": "mail"},
					},
				},
			})
		case "AddDomainRecord":
			_ = json.NewEncoder(w).Encode(map[string]any{"RecordId": "r3"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer server.Close()

	provider := &aliyun{
		baseURL: server.URL, accessKeyID: "id", accessKeySecret: "secret", client: server.Client(),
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
	if len(records) != 2 || records[0].Name != "example.com" ||
		records[1].Name != "www.example.com" || records[1].Priority == nil ||
		*records[1].Priority != 10 {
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
}

func TestAliyunPercentEncode(t *testing.T) {
	if got := aliyunPercentEncode("a b*c~d/e"); got != "a%20b%2Ac~d%2Fe" {
		t.Fatalf("encoded = %q", got)
	}
}
