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

func powerdnsTestZone() map[string]any {
	return map[string]any{
		"id":   "example.com.",
		"name": "example.com.",
		"rrsets": []map[string]any{
			{
				"name": "www.example.com.", "type": "A", "ttl": 300,
				"records": []map[string]any{
					{"content": "1.1.1.1", "disabled": false},
					{"content": "2.2.2.2", "disabled": false},
				},
			},
			{
				"name": "example.com.", "type": "MX", "ttl": 600,
				"records":  []map[string]any{{"content": "10 mail.example.com.", "disabled": false}},
				"comments": []map[string]any{{"content": "primary mail"}},
			},
		},
	}
}

func TestPowerDNSListAndCreate(t *testing.T) {
	var patchBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret" {
			t.Errorf("X-API-Key = %q", r.Header.Get("X-API-Key"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/servers/localhost/zones":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "example.com.", "name": "example.com."},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/servers/localhost/zones/example.com.":
			_ = json.NewEncoder(w).Encode(powerdnsTestZone())
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/servers/localhost/zones/example.com.":
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &patchBody); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	provider := &powerdns{baseURL: server.URL + "/api/v1", apikey: "secret", client: server.Client()}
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
	if len(records) != 3 {
		t.Fatalf("records = %+v", records)
	}
	var mx *Record
	for index := range records {
		if records[index].Type == "MX" {
			mx = &records[index]
		}
	}
	if mx == nil || mx.Priority == nil || *mx.Priority != 10 || mx.Value != "mail.example.com." {
		t.Fatalf("mx = %+v", mx)
	}

	created, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "A", Name: "www.example.com", Value: "3.3.3.3", TTL: 300,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Value != "3.3.3.3" {
		t.Fatalf("created = %+v", created)
	}

	rrsets := patchBody["rrsets"].([]any)
	change := rrsets[0].(map[string]any)
	if change["changetype"] != "REPLACE" || change["name"] != "www.example.com." {
		t.Fatalf("change = %+v", change)
	}
	if got := len(change["records"].([]any)); got != 3 {
		t.Fatalf("records in rrset = %d, want 3", got)
	}
}

func TestPowerDNSDeleteLastRecord(t *testing.T) {
	var patchBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(powerdnsTestZone())
			return
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &patchBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	provider := &powerdns{baseURL: server.URL + "/api/v1", apikey: "secret", client: server.Client()}
	domain := RemoteDomain{ID: "example.com.", Name: "example.com"}
	id := powerdnsRecordID("example.com", "MX", "10 mail.example.com.")
	if err := provider.DeleteRecord(context.Background(), domain, id); err != nil {
		t.Fatal(err)
	}
	change := patchBody["rrsets"].([]any)[0].(map[string]any)
	if change["changetype"] != "DELETE" || change["name"] != "example.com." {
		t.Fatalf("change = %+v", change)
	}
}

func TestPowerDNSRecordID(t *testing.T) {
	id := powerdnsRecordID("www.example.com", "TXT", `"hello"`)
	name, recordType, content, err := decodePowerDNSRecordID(id)
	if err != nil {
		t.Fatal(err)
	}
	if name != "www.example.com" || recordType != "TXT" || content != `"hello"` {
		t.Fatalf("decoded = %q %q %q", name, recordType, content)
	}
	if _, _, _, err := decodePowerDNSRecordID("bad"); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("err = %v", err)
	}
}
