package api

import (
	"testing"

	"github.com/Yeqingky/dnsmgr-go/internal/dnsprovider"
)

func TestInScope(t *testing.T) {
	cases := []struct {
		name    string
		record  string
		sub     string
		allowed bool
	}{
		{name: "whole domain", record: "example.com", sub: "", allowed: true},
		{name: "subdomain prefix", record: "www.example.com", sub: "www", allowed: true},
		{name: "nested subdomain", record: "a.www.example.com", sub: "www", allowed: true},
		{name: "apex not allowed", record: "example.com", sub: "www", allowed: false},
		{name: "suffix trick", record: "notwww.example.com", sub: "www", allowed: false},
		{name: "other subdomain", record: "api.example.com", sub: "www", allowed: false},
		{name: "multi level", record: "a.b.example.com", sub: "a.b", allowed: true},
		{name: "multi level nested", record: "x.a.b.example.com", sub: "a.b", allowed: true},
		{name: "full record name", record: "www.example.com", sub: "www.example.com", allowed: true},
	}
	for _, testCase := range cases {
		if got := inScope(testCase.record, "example.com", testCase.sub); got != testCase.allowed {
			t.Errorf("%s: inScope(%q, %q) = %v, want %v",
				testCase.name, testCase.record, testCase.sub, got, testCase.allowed)
		}
	}
}

func TestFilterRecords(t *testing.T) {
	records := []dnsprovider.Record{
		{ID: "1", Name: "example.com"},
		{ID: "2", Name: "www.example.com"},
		{ID: "3", Name: "api.example.com"},
	}
	filtered := filterRecords(records, "example.com", "www")
	if len(filtered) != 1 || filtered[0].ID != "2" {
		t.Fatalf("filtered = %+v, want only record 2", filtered)
	}

	if all := filterRecords(records, "example.com", ""); len(all) != 3 {
		t.Fatalf("unrestricted filter returned %d records, want 3", len(all))
	}
}
