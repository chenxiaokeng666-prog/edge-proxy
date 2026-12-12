package config

import (
	"net"
	"strings"
)

type Snapshot struct {
	Raw            *FullConfig
	BackendsById   map[string]*BackendConfig
	PoliciesById   map[string]*SecurityPolicy
	VHostsByDomain map[string]*VirtualHost
}

// NormalizeHost reduces a Host header to the form used for matching. Host names
// are case-insensitive and may carry a port.
func NormalizeHost(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.ToLower(host)
}

// VirtualHostForHost finds the virtual host serving a Host header. Routing and
// security policies must both use it: if they disagreed about which names match,
// a request could be routed without its rate limit.
func (s *Snapshot) VirtualHostForHost(host string) *VirtualHost {
	if s == nil || s.Raw == nil {
		return nil
	}

	host = NormalizeHost(host)
	for i := range s.Raw.VirtualHosts {
		if strings.EqualFold(s.Raw.VirtualHosts[i].Domain, host) {
			return &s.Raw.VirtualHosts[i]
		}
	}
	return nil
}

func BuildSnapshot(cfg *FullConfig) *Snapshot {
	if cfg == nil {
		return nil
	}

	snapshot := &Snapshot{
		Raw:            cfg,
		BackendsById:   make(map[string]*BackendConfig, len(cfg.Backends)),
		PoliciesById:   make(map[string]*SecurityPolicy, len(cfg.Security.Policies)),
		VHostsByDomain: make(map[string]*VirtualHost, len(cfg.VirtualHosts)),
	}

	for _, backend := range cfg.Backends {
		if backend == nil {
			continue
		}
		snapshot.BackendsById[backend.Id] = backend
	}

	for i := range cfg.Security.Policies {
		policy := &cfg.Security.Policies[i]
		snapshot.PoliciesById[policy.Id] = policy
	}

	for i := range cfg.VirtualHosts {
		vhost := &cfg.VirtualHosts[i]
		snapshot.VHostsByDomain[vhost.Domain] = vhost
	}

	return snapshot
}
