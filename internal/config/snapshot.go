package config

import (
	"net"
	"strings"
)

type Snapshot struct {
	Raw            *FullConfig
	BackendsById   map[string]*BackendConfig
	PoliciesById   map[string]*SecurityPolicy
	VHostsByDomain map[string]*VirtualHost // keyed by NormalizeHost(Domain)
}

// NormalizeHost reduces a Host header or a configured domain to the form used
// for matching: lowercase, without a port, without the brackets of an IPv6
// address and without the final dot of a fully qualified name.
func NormalizeHost(host string) string {
	for {
		next := host
		if name, _, err := net.SplitHostPort(next); err == nil {
			next = name
		} else if strings.HasPrefix(next, "[") && strings.HasSuffix(next, "]") {
			next = next[1 : len(next)-1]
		}
		next = strings.TrimRight(next, ".")
		if next == host {
			break
		}
		host = next
	}
	return strings.ToLower(host)
}

// VirtualHostForHost finds the virtual host serving a Host header. Routing and
// security policies must both use it: if they disagreed about which names match,
// a request could be routed without its rate limit.
func (s *Snapshot) VirtualHostForHost(host string) *VirtualHost {
	if s == nil {
		return nil
	}
	return s.VHostsByDomain[NormalizeHost(host)]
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
		snapshot.VHostsByDomain[NormalizeHost(vhost.Domain)] = vhost
	}

	return snapshot
}
