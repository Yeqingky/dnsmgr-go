package dnsprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGoEdgeTokenAndLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		if r.URL.Path == "/APIAccessTokenService/getAPIAccessToken" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{"token": "edge-token"},
			})
			return
		}
		if r.Header.Get("X-Edge-Access-Token") != "edge-token" {
			t.Errorf("token header = %q", r.Header.Get("X-Edge-Access-Token"))
		}
		switch r.URL.Path {
		case "/NSDomainService/listNSDomains":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"nsDomains": []map[string]any{{"id": 8, "name": "example.com"}},
				},
			})
		case "/NSRecordService/listNSRecords":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"nsRecords": []map[string]any{
						{"id": 5, "name": "@", "type": "A", "value": "1.1.1.1", "ttl": 300, "isOn": true},
						{"id": 6, "name": "www", "type": "MX", "value": "mail.example.com", "ttl": 600, "mxPriority": 10, "description": "mail"},
					},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"nsRecordId": 77}})
		}
	}))
	defer server.Close()

	provider := &goedge{
		baseURL: server.URL, accessKeyID: "id", accessKey: "key",
		userType: "admin", nsClusterID: 3, client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "8" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].Name != "www.example.com" ||
		records[1].Priority == nil || *records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}
}

func TestGoEdgeWriteOperations(t *testing.T) {
	payloads := map[string]map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/APIAccessTokenService/getAPIAccessToken" {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"token": "t"}})
			return
		}
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		payloads[r.URL.Path] = payload
		data := map[string]any{}
		if r.URL.Path == "/NSRecordService/createNSRecord" {
			data["nsRecordId"] = 77
		}
		if r.URL.Path == "/NSRecordService/findNSRecord" {
			data["nsRecord"] = map[string]any{"isOn": true, "weight": 3}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": data})
	}))
	defer server.Close()

	provider := &goedge{
		baseURL: server.URL, accessKeyID: "id", accessKey: "key",
		userType: "user", nsClusterID: 3, client: server.Client(),
	}
	domain := RemoteDomain{ID: "8", Name: "example.com"}
	priority := 9
	created, err := provider.CreateRecord(context.Background(), domain, RecordInput{
		Type: "MX", Name: "www.example.com", Value: "mail.example.com", TTL: 120, Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "77" {
		t.Fatalf("created = %+v", created)
	}
	create := payloads["/NSRecordService/createNSRecord"]
	if create["name"] != "www" || create["mxPriority"] != float64(9) || create["nsDomainId"] != float64(8) {
		t.Fatalf("create payload = %v", create)
	}

	if _, err := provider.UpdateRecord(context.Background(), domain, "77", RecordInput{
		Type: "A", Name: "example.com", Value: "2.2.2.2",
	}); err != nil {
		t.Fatal(err)
	}
	update := payloads["/NSRecordService/updateNSRecord"]
	if update["nsRecordId"] != float64(77) || update["weight"] != float64(3) || update["isOn"] != true {
		t.Fatalf("update payload = %v", update)
	}

	if err := provider.DeleteRecord(context.Background(), domain, "77"); err != nil {
		t.Fatal(err)
	}
	if payloads["/NSRecordService/deleteNSRecord"]["nsRecordId"] != float64(77) {
		t.Fatalf("delete payload = %v", payloads["/NSRecordService/deleteNSRecord"])
	}
}
