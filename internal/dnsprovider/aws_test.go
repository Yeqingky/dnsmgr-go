package dnsprovider

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAWSSignAndLists(t *testing.T) {
	var changeBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		headers := map[string]string{
			"Host":       r.Host,
			"X-Amz-Date": r.Header.Get("X-Amz-Date"),
		}
		if contentType := r.Header.Get("Content-Type"); contentType != "" {
			headers["Content-Type"] = contentType
		}
		date, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
		expected := awsSignature("ak", "sk", "us-east-1", "route53",
			r.Method, r.URL.Path, r.URL.Query(), headers, body, date)
		if r.Header.Get("Authorization") != expected {
			t.Errorf("authorization mismatch on %s %s", r.Method, r.URL.Path)
		}
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/hostedzone"):
			_, _ = io.WriteString(w, `<ListHostedZonesResponse>
<HostedZones><HostedZone><Id>/hostedzone/Z1</Id><Name>example.com.</Name></HostedZone></HostedZones>
<IsTruncated>false</IsTruncated></ListHostedZonesResponse>`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/rrset"):
			if r.URL.Query().Get("name") != "" {
				_, _ = io.WriteString(w, `<ListResourceRecordSetsResponse><ResourceRecordSets>
<ResourceRecordSet><Name>example.com.</Name><Type>MX</Type><TTL>600</TTL>
<ResourceRecords><ResourceRecord><Value>10 mail.example.com.</Value></ResourceRecord></ResourceRecords>
</ResourceRecordSet></ResourceRecordSets><IsTruncated>false</IsTruncated></ListResourceRecordSetsResponse>`)
				return
			}
			_, _ = io.WriteString(w, `<ListResourceRecordSetsResponse><ResourceRecordSets>
<ResourceRecordSet><Name>www.example.com.</Name><Type>A</Type><TTL>300</TTL>
<ResourceRecords><ResourceRecord><Value>1.2.3.4</Value></ResourceRecord></ResourceRecords>
</ResourceRecordSet>
<ResourceRecordSet><Name>example.com.</Name><Type>MX</Type><TTL>600</TTL>
<ResourceRecords><ResourceRecord><Value>10 mail.example.com.</Value></ResourceRecord></ResourceRecords>
</ResourceRecordSet>
</ResourceRecordSets><IsTruncated>false</IsTruncated></ListResourceRecordSetsResponse>`)
		case r.Method == http.MethodPost:
			changeBody = string(body)
			_, _ = io.WriteString(w, `<ChangeResourceRecordSetsResponse/>`)
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	provider := &aws{
		baseURL: server.URL, endpoint: host, accessKey: "ak", secretKey: "sk",
		region: "us-east-1", service: "route53", version: "2013-04-01", client: server.Client(),
	}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "Z1" || domains[0].Name != "example.com" {
		t.Fatalf("domains = %+v", domains)
	}
	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "www.example.com" ||
		records[1].Priority == nil || *records[1].Priority != 10 ||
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
	if created.ID == "" {
		t.Fatalf("created = %+v", created)
	}
	var change struct {
		Batch struct {
			Changes []struct {
				Action string `xml:"Action"`
				Set    struct {
					Name    string `xml:"Name"`
					Type    string `xml:"Type"`
					TTL     int    `xml:"TTL"`
					Records []struct {
						Value string `xml:"Value"`
					} `xml:"ResourceRecords>ResourceRecord"`
				} `xml:"ResourceRecordSet"`
			} `xml:"Changes>Change"`
		} `xml:"ChangeBatch"`
	}
	if err := xml.Unmarshal([]byte(changeBody), &change); err != nil {
		t.Fatal(err)
	}
	entry := change.Batch.Changes[0]
	if entry.Action != "UPSERT" || entry.Set.Name != "mail.example.com." ||
		entry.Set.Records[0].Value != "5 mx.example.com." {
		t.Fatalf("change = %+v", entry)
	}

	if err := provider.DeleteRecord(context.Background(), domains[0], records[1].ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(changeBody, "<Action>DELETE</Action>") {
		t.Fatalf("delete change = %s", changeBody)
	}
}
