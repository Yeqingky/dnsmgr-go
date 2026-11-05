package dnsprovider

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type henet struct {
	baseURL  string
	username string
	password string
	client   *http.Client
	loggedIn bool
}

func henetMeta() Meta {
	return Meta{
		Type: "henet",
		Name: "HE.net DNS",
		Fields: []Field{
			{Key: "username", Label: "用户名/邮箱", Type: "text", Required: true},
			{Key: "password", Label: "密码", Type: "password", Required: true, Secret: true},
		},
	}
}

func newHENet(config map[string]string) (Provider, error) {
	username := strings.TrimSpace(config["username"])
	password := strings.TrimSpace(config["password"])
	if username == "" || password == "" {
		return nil, fmt.Errorf("henet: username and password are required")
	}
	jar, _ := cookiejar.New(nil)
	return &henet{
		baseURL:  "https://dns.he.net",
		username: username,
		password: password,
		client:   &http.Client{Timeout: 20 * time.Second, Jar: jar},
	}, nil
}

func (h *henet) do(ctx context.Context, method, path string, form url.Values) (string, error) {
	target := h.baseURL + path
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Referer", h.baseURL+"/")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("henet: HTTP 请求失败: %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (h *henet) login(ctx context.Context) error {
	if h.loggedIn {
		return nil
	}
	if _, err := h.do(ctx, http.MethodGet, "/", nil); err != nil {
		return err
	}
	page, err := h.do(ctx, http.MethodPost, "/", url.Values{
		"email": {h.username},
		"pass":  {h.password},
	})
	if err != nil {
		return err
	}
	lower := strings.ToLower(page)
	if strings.Contains(lower, "incorrect") || strings.Contains(lower, "invalid password") {
		return fmt.Errorf("henet: 用户名或密码错误")
	}
	if strings.Contains(lower, `name="email"`) && !strings.Contains(lower, "hosted_dns_zoneid") {
		return fmt.Errorf("henet: 登录失败")
	}
	h.loggedIn = true
	return nil
}

func henetCellText(cell string) string {
	stripped := regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(cell, " ")
	stripped = html.UnescapeString(stripped)
	return strings.Join(strings.Fields(stripped), " ")
}

func henetCells(row string) []string {
	matches := regexp.MustCompile(`(?is)<td[^>]*>(.*?)</td>`).FindAllStringSubmatch(row, -1)
	cells := make([]string, 0, len(matches))
	for _, match := range matches {
		cells = append(cells, henetCellText(match[1]))
	}
	return cells
}

func (h *henet) ListDomains(ctx context.Context) ([]RemoteDomain, error) {
	if err := h.login(ctx); err != nil {
		return nil, err
	}
	page, err := h.do(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return nil, err
	}

	domains := []RemoteDomain{}
	seen := map[string]bool{}
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?is)onclick="delete_dom\(this\);"[^>]*name="([^"]+)"[^>]*value="(\d+)"`),
		regexp.MustCompile(`(?is)name="([^"]+)"[^>]*value="(\d+)"[^>]*onclick="delete_dom\(this\);"`),
	}
	for _, pattern := range patterns {
		for _, match := range pattern.FindAllStringSubmatch(page, -1) {
			name := html.UnescapeString(match[1])
			id := match[2]
			if name == "" || seen[id] {
				continue
			}
			seen[id] = true
			domains = append(domains, RemoteDomain{ID: id, Name: name})
		}
	}
	if len(domains) == 0 {
		pattern := regexp.MustCompile(`(?is)hosted_dns_zoneid=(\d+)[^"']*["'][^>]*>\s*([^<]+)\s*<`)
		for _, match := range pattern.FindAllStringSubmatch(page, -1) {
			name := strings.TrimSpace(html.UnescapeString(match[2]))
			if name == "" || seen[match[1]] {
				continue
			}
			seen[match[1]] = true
			domains = append(domains, RemoteDomain{ID: match[1], Name: name})
		}
	}
	return domains, nil
}

func henetFullName(name, domainName string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || name == "@" || strings.EqualFold(name, domainName) {
		return domainName
	}
	if strings.HasSuffix(strings.ToLower(name), "."+strings.ToLower(domainName)) {
		return name
	}
	return name + "." + domainName
}

func henetNormalizeValue(value, recordType string) string {
	value = strings.TrimSpace(value)
	if strings.EqualFold(recordType, "TXT") {
		return strings.Trim(value, `"`)
	}
	return value
}

func (h *henet) ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error) {
	if err := h.login(ctx); err != nil {
		return nil, err
	}
	page, err := h.do(ctx, http.MethodGet,
		"/index.cgi?hosted_dns_zoneid="+url.QueryEscape(domain.ID)+"&menu=edit_zone&hosted_dns_editzone=", nil)
	if err != nil {
		return nil, err
	}

	records := []Record{}
	rows := regexp.MustCompile(`(?is)<tr[^>]*class="dns_tr"[^>]*>.*?</tr>`).FindAllString(page, -1)
	for _, row := range rows {
		cells := henetCells(row)
		if len(cells) < 7 {
			continue
		}
		recordID := ""
		if match := regexp.MustCompile(`\bid="(\d+)"`).FindStringSubmatch(row); match != nil {
			recordID = match[1]
		} else if _, err := strconv.Atoi(cells[1]); err == nil {
			recordID = cells[1]
		}
		if recordID == "" {
			continue
		}
		recordType := strings.ToUpper(cells[3])
		var priority *int
		if parsed, err := strconv.Atoi(cells[5]); err == nil {
			priority = &parsed
		}
		ttl, _ := strconv.Atoi(cells[4])
		records = append(records, Record{
			ID:       recordID,
			Type:     recordType,
			Name:     henetFullName(cells[2], domain.Name),
			Value:    henetNormalizeValue(cells[6], recordType),
			TTL:      ttl,
			Priority: priority,
		})
	}
	return records, nil
}

func henetRecordForm(domain RemoteDomain, recordID string, input RecordInput) url.Values {
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := strings.TrimSpace(input.Value)
	if recordType == "TXT" {
		value = strings.Trim(value, `"`)
	}
	priority := ""
	if recordType == "MX" && input.Priority != nil {
		priority = strconv.Itoa(*input.Priority)
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	return url.Values{
		"account":             {""},
		"menu":                {"edit_zone"},
		"Type":                {recordType},
		"hosted_dns_zoneid":   {domain.ID},
		"hosted_dns_recordid": {recordID},
		"hosted_dns_editzone": {"1"},
		"Priority":            {priority},
		"Name":                {henetFullName(input.Name, domain.Name)},
		"Content":             {value},
		"TTL":                 {strconv.Itoa(ttl)},
	}
}

func henetResult(id string, input RecordInput) Record {
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 600
	}
	return Record{
		ID:       id,
		Type:     strings.ToUpper(strings.TrimSpace(input.Type)),
		Name:     strings.TrimSuffix(strings.TrimSpace(input.Name), "."),
		Value:    strings.TrimSpace(input.Value),
		TTL:      ttl,
		Priority: input.Priority,
	}
}

func (h *henet) lookupRecordID(ctx context.Context, domain RemoteDomain, input RecordInput) string {
	records, err := h.ListRecords(ctx, domain)
	if err != nil {
		return ""
	}
	name := henetFullName(input.Name, domain.Name)
	recordType := strings.ToUpper(strings.TrimSpace(input.Type))
	value := henetNormalizeValue(input.Value, recordType)
	for _, record := range records {
		if strings.EqualFold(record.Name, name) && record.Type == recordType && record.Value == value {
			return record.ID
		}
	}
	return ""
}

func (h *henet) CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error) {
	if err := h.login(ctx); err != nil {
		return Record{}, err
	}
	form := henetRecordForm(domain, "", input)
	form.Set("hosted_dns_editrecord", "Submit")
	page, err := h.do(ctx, http.MethodPost, "/index.cgi", form)
	if err != nil {
		return Record{}, err
	}
	if !strings.Contains(strings.ToLower(page), "successfully added new record") {
		return Record{}, fmt.Errorf("henet: 添加解析失败")
	}
	return henetResult(h.lookupRecordID(ctx, domain, input), input), nil
}

func (h *henet) UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error) {
	if err := h.login(ctx); err != nil {
		return Record{}, err
	}
	form := henetRecordForm(domain, recordID, input)
	form.Set("hosted_dns_editrecord", "Update")
	page, err := h.do(ctx, http.MethodPost, "/index.cgi", form)
	if err != nil {
		return Record{}, err
	}
	if !strings.Contains(strings.ToLower(page), "successfully updated record") {
		return Record{}, fmt.Errorf("henet: 更新解析失败")
	}
	return henetResult(recordID, input), nil
}

func (h *henet) DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error {
	if err := h.login(ctx); err != nil {
		return err
	}
	page, err := h.do(ctx, http.MethodPost, "/index.cgi", url.Values{
		"menu":                  {"edit_zone"},
		"hosted_dns_zoneid":     {domain.ID},
		"hosted_dns_recordid":   {recordID},
		"hosted_dns_editzone":   {"1"},
		"hosted_dns_delrecord":  {"1"},
		"hosted_dns_delconfirm": {"delete"},
	})
	if err != nil {
		return err
	}
	if !strings.Contains(strings.ToLower(page), "successfully removed record") {
		return fmt.Errorf("henet: 删除解析失败")
	}
	return nil
}
