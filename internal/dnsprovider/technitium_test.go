package dnsprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func technitiumServer(t *testing.T, onForm func(path string, form map[string][]string)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/zones/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"response": map[string]any{
					"zones": []map[string]any{{"name": "example.com"}, {"name": "other.com"}},
				},
			})
		case "/api/zones/records/get":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "ok",
				"response": map[string]any{
					"records": []map[string]any{
						{
							"name": "www.example.com", "type": "A", "ttl": 300,
							"rData": map[string]any{"ipAddress": "1.2.3.4"},
						},
						{
							"name": "example.com", "type": "MX", "ttl": 600,
							"rData":    map[string]any{"exchange": "mail.example.com", "preference": 10},
							"comments": "primary",
						},
						{
							"name": "_sip._tcp.example.com", "type": "SRV", "ttl": 120,
							"rData": map[string]any{"priority": 1, "weight": 2, "port": 5060, "target": "sip.example.com"},
						},
					},
				},
			})
		default:
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			onForm(r.URL.Path, r.PostForm)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": map[string]any{}})
		}
	}))
}

func TestTechnitiumListRecords(t *testing.T) {
	server := technitiumServer(t, func(string, map[string][]string) {})
	defer server.Close()
	provider := &technitium{baseURL: server.URL + "/api", token: "token", client: server.Client()}

	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 2 || domains[0].Name != "example.com" {
		t.Fatalf("domains = %+v", domains)
	}

	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %+v", records)
	}
	if records[1].Priority == nil || *records[1].Priority != 10 || records[1].Value != "mail.example.com" {
		t.Fatalf("mx = %+v", records[1])
	}
	if records[2].Value != "1 2 5060 sip.example.com" {
		t.Fatalf("srv = %+v", records[2])
	}
}

func TestTechnitiumCreateUpdateDelete(t *testing.T) {
	forms := map[string]map[string][]string{}
	server := technitiumServer(t, func(path string, form map[string][]string) {
		forms[path] = form
	})
	defer server.Close()
	provider := &technitium{baseURL: server.URL + "/api", token: "token", client: server.Client()}
	domain := RemoteDomain{ID: "example.com", Name: "example.com"}

	priority := 5
	created, err := provider.CreateRecord(context.Background(), domain, RecordInput{
		Type: "MX", Name: "example.com", Value: "mail.example.com", TTL: 300, Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	add := forms["/api/zones/records/add"]
	if add == nil {
		t.Fatalf("no add form; forms = %#v", forms)
	}
	if add["domain"][0] != "example.com" || add["type"][0] != "MX" ||
		add["exchange"][0] != "mail.example.com" || add["preference"][0] != "5" {
		t.Fatalf("add form = %v", add)
	}

	updated, err := provider.UpdateRecord(context.Background(), domain, created.ID, RecordInput{
		Type: "MX", Name: "mail.example.com", Value: "mail2.example.com", TTL: 600, Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	update := forms["/api/zones/records/update"]
	if update["domain"][0] != "example.com" || update["newDomain"][0] != "mail.example.com" ||
		update["newExchange"][0] != "mail2.example.com" {
		t.Fatalf("update form = %v", update)
	}

	if err := provider.DeleteRecord(context.Background(), domain, updated.ID); err != nil {
		t.Fatal(err)
	}
	del := forms["/api/zones/records/delete"]
	if del["domain"][0] != "mail.example.com" || del["type"][0] != "MX" ||
		del["exchange"][0] != "mail2.example.com" {
		t.Fatalf("delete form = %v", del)
	}
}
