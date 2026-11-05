package dnsprovider

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestDNSMgrListAndSign(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		timestamp := r.PostForm.Get("timestamp")
		expected := md5.Sum([]byte("100" + timestamp + "secret"))
		if r.PostForm.Get("sign") != hex.EncodeToString(expected[:]) {
			t.Errorf("invalid sign for %s", r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/domain":
			if r.PostForm.Get("offset") != "0" {
				t.Errorf("offset = %q", r.PostForm.Get("offset"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rows": []map[string]any{
					{"id": 9, "name": "example.com", "recordcount": 2},
				},
				"total": 1,
			})
		case "/api/record/data/9":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rows": []map[string]any{
					{"RecordId": 11, "Name": "@", "Type": "A", "Value": "1.2.3.4", "TTL": 600, "MX": 0},
					{"RecordId": 12, "Name": "www", "Type": "MX", "Value": "mail.example.com", "TTL": 600, "MX": 10, "Remark": "mail"},
				},
				"total": 2,
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	provider := &dnsmgrClient{baseURL: server.URL, uid: "100", key: "secret", client: server.Client()}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "9" {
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

func TestDNSMgrWriteOperations(t *testing.T) {
	forms := map[string]url.Values{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		forms[r.URL.Path] = r.PostForm
		switch r.URL.Path {
		case "/api/record/add/9":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": 33})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": true})
		}
	}))
	defer server.Close()

	provider := &dnsmgrClient{baseURL: server.URL, uid: "100", key: "secret", client: server.Client()}
	domain := RemoteDomain{ID: "9", Name: "example.com"}
	priority := 5
	created, err := provider.CreateRecord(context.Background(), domain, RecordInput{
		Type: "MX", Name: "www.example.com", Value: "mail.example.com", TTL: 120, Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "33" {
		t.Fatalf("created = %+v", created)
	}
	add := forms["/api/record/add/9"]
	if add.Get("name") != "www" || add.Get("mx") != "5" || add.Get("ttl") != "120" {
		t.Fatalf("add form = %v", add)
	}

	if _, err := provider.UpdateRecord(context.Background(), domain, "33", RecordInput{
		Type: "A", Name: "example.com", Value: "2.2.2.2", TTL: 600,
	}); err != nil {
		t.Fatal(err)
	}
	update := forms["/api/record/update/9"]
	if update.Get("recordid") != "33" || update.Get("name") != "@" || update.Get("value") != "2.2.2.2" {
		t.Fatalf("update form = %v", update)
	}

	if err := provider.DeleteRecord(context.Background(), domain, "33"); err != nil {
		t.Fatal(err)
	}
	if forms["/api/record/delete/9"].Get("recordid") != "33" {
		t.Fatalf("delete form = %v", forms["/api/record/delete/9"])
	}
}
