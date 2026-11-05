package dnsprovider

import (
	"context"
	"fmt"
)

// RemoteDomain is a domain returned by a DNS provider.
type RemoteDomain struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Record is a DNS record normalized across providers.
type Record struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	TTL      int    `json:"ttl"`
	Proxied  bool   `json:"proxied"`
	Priority *int   `json:"priority,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// RecordInput is the payload accepted when creating or updating a record.
type RecordInput struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	TTL      int    `json:"ttl"`
	Proxied  bool   `json:"proxied"`
	Priority *int   `json:"priority,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// Provider is a DNS service adapter.
type Provider interface {
	ListDomains(ctx context.Context) ([]RemoteDomain, error)
	ListRecords(ctx context.Context, domain RemoteDomain) ([]Record, error)
	CreateRecord(ctx context.Context, domain RemoteDomain, input RecordInput) (Record, error)
	UpdateRecord(ctx context.Context, domain RemoteDomain, recordID string, input RecordInput) (Record, error)
	DeleteRecord(ctx context.Context, domain RemoteDomain, recordID string) error
}

// Field describes one account configuration input.
type Field struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Type        string `json:"type"`
	Placeholder string `json:"placeholder,omitempty"`
	Help        string `json:"help,omitempty"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
}

// Meta describes a provider type for account forms.
type Meta struct {
	Type   string  `json:"type"`
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
}

type factory func(config map[string]string) (Provider, error)

// Registry maps provider types to their implementations.
type Registry struct {
	metas     []Meta
	factories map[string]factory
}

func NewRegistry() *Registry {
	registry := &Registry{factories: map[string]factory{}}
	registry.register(cloudflareMeta(), newCloudflare)
	registry.register(powerDNSMeta(), newPowerDNS)
	registry.register(technitiumMeta(), newTechnitium)
	registry.register(dynv6Meta(), newDynv6)
	registry.register(dnsmgrMeta(), newDNSMgr)
	registry.register(goedgeMeta(), newGoEdge)
	registry.register(aliyunMeta(), newAliyun)
	registry.register(aliyunesaMeta(), newAliyunESA)
	registry.register(dnspodMeta(), newDNSPod)
	registry.register(tencentEOMeta(), newTencentEO)
	registry.register(huaweiMeta(), newHuawei)
	registry.register(baiduMeta(), newBaidu)
	registry.register(huoshanMeta(), newHuoshan)
	registry.register(jdcloudMeta(), newJDCloud)
	registry.register(qingcloudMeta(), newQingCloud)
	registry.register(westMeta(), newWest)
	registry.register(btMeta(), newBT)
	registry.register(dnslaMeta(), newDNSLA)
	registry.register(spaceshipMeta(), newSpaceship)
	registry.register(namesiloMeta(), newNamesilo)
	registry.register(henetMeta(), newHENet)
	registry.register(awsMeta(), newAWS)
	return registry
}

func (r *Registry) register(meta Meta, f factory) {
	r.metas = append(r.metas, meta)
	r.factories[meta.Type] = f
}

func (r *Registry) Metas() []Meta {
	return r.metas
}

func (r *Registry) Meta(providerType string) (Meta, bool) {
	for _, meta := range r.metas {
		if meta.Type == providerType {
			return meta, true
		}
	}
	return Meta{}, false
}

func (r *Registry) New(providerType string, config map[string]string) (Provider, error) {
	f, ok := r.factories[providerType]
	if !ok {
		return nil, fmt.Errorf("unsupported provider type %q", providerType)
	}
	return f(config)
}

func cloudflareMeta() Meta {
	return Meta{
		Type: "cloudflare",
		Name: "Cloudflare",
		Fields: []Field{{
			Key:         "api_token",
			Label:       "API Token",
			Type:        "password",
			Placeholder: "Zone.DNS 编辑权限的 API Token",
			Help:        "在 Cloudflare 控制台创建拥有 Zone.DNS 编辑权限的 API Token",
			Required:    true,
			Secret:      true,
		}},
	}
}
