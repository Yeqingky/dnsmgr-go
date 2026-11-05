package dnsprovider

import "testing"

func TestRegistryCoversAllProviders(t *testing.T) {
	registry := NewRegistry()
	metas := registry.Metas()
	if len(metas) != 22 {
		t.Fatalf("registered %d providers, want 22", len(metas))
	}

	configs := map[string]map[string]string{
		"cloudflare": {"api_token": "token"},
		"powerdns":   {"ip": "127.0.0.1", "port": "8081", "apikey": "key"},
		"technitium": {"url": "http://127.0.0.1:5380", "token": "token"},
		"dynv6":      {"token": "token"},
		"dnsmgr":     {"base_url": "http://127.0.0.1", "uid": "1", "key": "key"},
		"goedge":     {"base_url": "http://127.0.0.1", "accessKeyId": "key", "accessKey": "key", "nsClusterId": "1"},
		"aliyun":     {"AccessKeyId": "key", "AccessKeySecret": "secret"},
		"aliyunesa":  {"AccessKeyId": "key", "AccessKeySecret": "secret"},
		"dnspod":     {"SecretId": "id", "SecretKey": "key"},
		"tencenteo":  {"SecretId": "id", "SecretKey": "key"},
		"huawei":     {"AccessKeyId": "key", "SecretAccessKey": "secret"},
		"baidu":      {"AccessKeyId": "key", "SecretAccessKey": "secret"},
		"huoshan":    {"AccessKeyId": "key", "SecretAccessKey": "secret"},
		"jdcloud":    {"AccessKeyId": "key", "AccessKeySecret": "secret"},
		"qingcloud":  {"access_key_id": "key", "secret_access_key": "secret"},
		"west":       {"username": "user", "api_password": "pass"},
		"bt":         {"account_id": "1", "access_key": "key", "secret_key": "secret"},
		"dnsla":      {"apiid": "id", "apisecret": "secret"},
		"spaceship":  {"api_key": "key", "api_secret": "secret"},
		"namesilo":   {"api_key": "key"},
		"henet":      {"username": "user", "password": "pass"},
		"aws":        {"AccessKeyId": "key", "SecretAccessKey": "secret"},
	}

	seen := map[string]bool{}
	for _, meta := range metas {
		if meta.Type == "" || meta.Name == "" || len(meta.Fields) == 0 {
			t.Errorf("incomplete meta: %+v", meta)
		}
		if seen[meta.Type] {
			t.Errorf("duplicate provider type %q", meta.Type)
		}
		seen[meta.Type] = true

		config, ok := configs[meta.Type]
		if !ok {
			t.Errorf("missing test config for %q", meta.Type)
			continue
		}
		for _, field := range meta.Fields {
			if field.Key == "" || field.Label == "" {
				t.Errorf("%s has incomplete field: %+v", meta.Type, field)
			}
		}
		provider, err := registry.New(meta.Type, config)
		if err != nil {
			t.Errorf("cannot construct %q: %v", meta.Type, err)
			continue
		}
		if provider == nil {
			t.Errorf("constructor for %q returned nil", meta.Type)
		}
	}
}
