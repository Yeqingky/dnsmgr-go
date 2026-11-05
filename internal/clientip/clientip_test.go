package clientip

import (
	"net/http/httptest"
	"testing"
)

func TestResolve(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	request.Header.Set("X-Forwarded-For", "203.0.113.80, 198.51.100.2")
	request.Header.Set("X-Real-IP", "203.0.113.81")

	cases := []struct {
		source string
		want   string
	}{
		{source: "", want: "192.0.2.10"},
		{source: "REMOTE_ADDR", want: "192.0.2.10"},
		{source: "HTTP_X_FORWARDED_FOR", want: "203.0.113.80"},
		{source: "HTTP_X_REAL_IP", want: "203.0.113.81"},
		{source: "http_x_forwarded_for", want: "203.0.113.80"},
		{source: "HTTP_MISSING", want: "192.0.2.10"},
		{source: "INVALID", want: "192.0.2.10"},
	}
	for _, testCase := range cases {
		if got := Resolve(request, testCase.source); got != testCase.want {
			t.Errorf("Resolve(%q) = %q, want %q", testCase.source, got, testCase.want)
		}
	}
}

func TestCandidates(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	request.Header.Set("X-Forwarded-For", "203.0.113.10, 198.51.100.2")
	request.Header.Set("X-Real-IP", "2001:db8::10")
	request.Header.Set("EO-Connecting-IP", "203.0.113.11")
	request.Header.Set("X-No-IP", "not-an-address")
	request.Header.Set("Accept", "text/html")

	candidates := Candidates(request)
	want := []Source{
		{Source: "REMOTE_ADDR", IP: "192.0.2.10"},
		{Source: "HTTP_EO_CONNECTING_IP", IP: "203.0.113.11"},
		{Source: "HTTP_X_FORWARDED_FOR", IP: "203.0.113.10"},
		{Source: "HTTP_X_REAL_IP", IP: "2001:db8::10"},
	}
	if len(candidates) != len(want) {
		t.Fatalf("Candidates() = %+v, want %+v", candidates, want)
	}
	for index := range want {
		if candidates[index] != want[index] {
			t.Fatalf("Candidates()[%d] = %+v, want %+v", index, candidates[index], want[index])
		}
	}
}

func TestValidSource(t *testing.T) {
	valid := []string{"", "REMOTE_ADDR", "HTTP_X_FORWARDED_FOR", "HTTP_EO_CONNECTING_IP", "http_x_real_ip"}
	for _, source := range valid {
		if !ValidSource(source) {
			t.Errorf("ValidSource(%q) = false", source)
		}
	}
	invalid := []string{"X-Forwarded-For", "HTTP_", "HTTP_X-FORWARDED-FOR", "REMOTE_ADDR_EXTRA", "HTTP_X FORWARDED"}
	for _, source := range invalid {
		if ValidSource(source) {
			t.Errorf("ValidSource(%q) = true", source)
		}
	}
}
