package dnsprovider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func henetRecordsPage(created bool) string {
	rows := `
<tr class="dns_tr" id="555">
<td><input type="checkbox"></td><td>555</td><td>www.example.com</td><td>A</td><td>300</td><td></td><td>1.2.3.4</td><td>edit</td>
</tr>
<tr class="dns_tr" id="556">
<td><input type="checkbox"></td><td>556</td><td>example.com</td><td>MX</td><td>600</td><td>10</td><td>mail.example.com</td><td>edit</td>
</tr>`
	if created {
		rows += `
<tr class="dns_tr" id="777">
<td><input type="checkbox"></td><td>777</td><td>api.example.com</td><td>A</td><td>600</td><td></td><td>2.0.2.0</td><td>edit</td>
</tr>`
	}
	return `<html><body><table>` + rows + `</table></body></html>`
}

func TestHENetLoginListAndWrite(t *testing.T) {
	forms := map[string]url.Values{}
	created := false
	loggedIn := false
	zonePage := `<html><body>
<input type="button" onclick="delete_dom(this);" name="example.com" value="12345">
</body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			if loggedIn {
				_, _ = io.WriteString(w, zonePage)
				return
			}
			_, _ = io.WriteString(w, `<html><body><form><input name="email"><input name="pass"></form></body></html>`)
		case r.Method == http.MethodPost && r.URL.Path == "/":
			_ = r.ParseForm()
			forms["login"] = r.PostForm
			loggedIn = true
			_, _ = io.WriteString(w, zonePage)
		case r.Method == http.MethodGet && r.URL.Path == "/index.cgi":
			_, _ = io.WriteString(w, henetRecordsPage(created))
		case r.Method == http.MethodPost && r.URL.Path == "/index.cgi":
			_ = r.ParseForm()
			switch r.PostForm.Get("hosted_dns_editrecord") {
			case "Submit":
				forms["create"] = r.PostForm
				created = true
				_, _ = io.WriteString(w, `<html>Successfully added new record</html>`)
			case "Update":
				forms["update"] = r.PostForm
				_, _ = io.WriteString(w, `<html>Successfully updated record</html>`)
			default:
				forms["delete"] = r.PostForm
				_, _ = io.WriteString(w, `<html>Successfully removed record</html>`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := &henet{baseURL: server.URL, username: "user@example.com", password: "pass", client: server.Client()}
	domains, err := provider.ListDomains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "12345" || domains[0].Name != "example.com" {
		t.Fatalf("domains = %+v", domains)
	}
	if forms["login"].Get("email") != "user@example.com" || forms["login"].Get("pass") != "pass" {
		t.Fatalf("login form = %v", forms["login"])
	}

	records, err := provider.ListRecords(context.Background(), domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "www.example.com" ||
		records[1].Priority == nil || *records[1].Priority != 10 {
		t.Fatalf("records = %+v", records)
	}

	priority := 5
	createdRecord, err := provider.CreateRecord(context.Background(), domains[0], RecordInput{
		Type: "A", Name: "api.example.com", Value: "2.0.2.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if createdRecord.ID != "777" {
		t.Fatalf("created = %+v", createdRecord)
	}
	create := forms["create"]
	if create.Get("Name") != "api.example.com" || create.Get("Type") != "A" || create.Get("TTL") != "600" {
		t.Fatalf("create form = %v", create)
	}

	if _, err := provider.UpdateRecord(context.Background(), domains[0], "556", RecordInput{
		Type: "MX", Name: "example.com", Value: "mail2.example.com", TTL: 600, Priority: &priority,
	}); err != nil {
		t.Fatal(err)
	}
	if forms["update"].Get("hosted_dns_recordid") != "556" || forms["update"].Get("Priority") != "5" {
		t.Fatalf("update form = %v", forms["update"])
	}

	if err := provider.DeleteRecord(context.Background(), domains[0], "556"); err != nil {
		t.Fatal(err)
	}
	if forms["delete"].Get("hosted_dns_recordid") != "556" ||
		!strings.Contains(forms["delete"].Get("hosted_dns_delconfirm"), "delete") {
		t.Fatalf("delete form = %v", forms["delete"])
	}
}
