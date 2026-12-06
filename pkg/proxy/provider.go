package proxy

import (
	"context"
	"fmt"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"aimili-vpngate-go/pkg/tunnel"
)

// EgressEndpoint is a provider-agnostic outbound network exit (VPNGate kernel/userland
// tunnel, user-imported SOCKS5/HTTP proxy, or future subscription/sing-box provider).
type EgressEndpoint struct {
	ID             string
	Provider       string
	Name           string
	Country        string
	LatencyMs      int
	Healthy        bool
	DialContext    func(ctx context.Context, network, addr string) (net.Conn, error)
	OpenPacketConn func() (net.PacketConn, error)
	OnSuccess      func()
	OnFailure      func()
}

// EgressProvider exposes heterogeneous outbound exits behind a single uniform interface.
type EgressProvider interface {
	Name() string
	ListEndpoints() []EgressEndpoint
	GetEndpoint(id string) *EgressEndpoint
}

// EgressRegistry holds registered egress providers and schedules bounded multi-endpoint failover.
type EgressRegistry struct {
	mu        sync.RWMutex
	order     []string
	providers map[string]EgressProvider
}

func NewEgressRegistry() *EgressRegistry {
	return &EgressRegistry{
		providers: make(map[string]EgressProvider),
	}
}

func (r *EgressRegistry) Register(p EgressProvider) {
	if r == nil || p == nil || p.Name() == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.providers[p.Name()]; !exists {
		r.order = append(r.order, p.Name())
	}
	r.providers[p.Name()] = p
}

func (r *EgressRegistry) Providers() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

func (r *EgressRegistry) ListAllEndpoints() []EgressEndpoint {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	provs := make([]EgressProvider, 0, len(r.order))
	for _, name := range r.order {
		if p := r.providers[name]; p != nil {
			provs = append(provs, p)
		}
	}
	r.mu.RUnlock()

	var all []EgressEndpoint
	for _, p := range provs {
		all = append(all, p.ListEndpoints()...)
	}
	return all
}

// ResolveByIDs returns healthy endpoints matching ids. If providerName is non-empty,
// lookup is scoped strictly to that provider; otherwise registered providers are searched in order.
func (r *EgressRegistry) ResolveByIDs(providerName string, ids []string) []EgressEndpoint {
	if r == nil || len(ids) == 0 {
		return nil
	}
	r.mu.RLock()
	var provs []EgressProvider
	if providerName != "" {
		if p := r.providers[providerName]; p != nil {
			provs = []EgressProvider{p}
		}
	} else {
		for _, name := range r.order {
			if p := r.providers[name]; p != nil {
				provs = append(provs, p)
			}
		}
	}
	r.mu.RUnlock()

	seen := make(map[string]bool, len(ids))
	res := make([]EgressEndpoint, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		for _, p := range provs {
			ep := p.GetEndpoint(id)
			if ep != nil && ep.Healthy && ep.DialContext != nil {
				seen[id] = true
				res = append(res, *ep)
				break
			}
		}
	}
	return res
}

// OrderEndpoints ranks candidate endpoints according to policy for primary + failover attempts.
func OrderEndpoints(candidates []EgressEndpoint, policy PortPolicy, rrCounter *atomic.Uint64) []EgressEndpoint {
	if len(candidates) <= 1 {
		return candidates
	}
	ordered := make([]EgressEndpoint, len(candidates))
	copy(ordered, candidates)

	switch policy {
	case PolicyLeastRTT:
		sort.SliceStable(ordered, func(i, j int) bool {
			li, lj := ordered[i].LatencyMs, ordered[j].LatencyMs
			if li <= 0 {
				li = 999999
			}
			if lj <= 0 {
				lj = 999999
			}
			return li < lj
		})
	case PolicyRandom:
		start := int(time.Now().UnixNano() % int64(len(ordered)))
		if start < 0 {
			start = -start
		}
		ordered = append(ordered[start:], ordered[:start]...)
	default: // PolicyRoundRobin / PolicyInterval
		var idx uint64
		if rrCounter != nil {
			idx = rrCounter.Add(1) - 1
		}
		start := int(idx % uint64(len(ordered)))
		ordered = append(ordered[start:], ordered[:start]...)
	}
	return ordered
}

// DialEndpointsWithFailover returns a dialer that tries up to maxAttempts distinct endpoints
// in order and fails closed when all bound endpoints fail.
func DialEndpointsWithFailover(ordered []EgressEndpoint, maxAttempts int) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if len(ordered) == 0 {
			return nil, fmt.Errorf("no healthy egress endpoints bound")
		}
		limit := maxAttempts
		if len(ordered) < limit {
			limit = len(ordered)
		}
		var lastErr error
		for i := 0; i < limit; i++ {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			ep := ordered[i]
			if ep.DialContext == nil {
				continue
			}
			conn, err := ep.DialContext(ctx, network, addr)
			if err == nil {
				if ep.OnSuccess != nil {
					ep.OnSuccess()
				}
				return conn, nil
			}
			lastErr = err
			if ep.OnFailure != nil {
				ep.OnFailure()
			}
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("all bound egress endpoints failed")
		}
		return nil, lastErr
	}
}

// TunnelPoolProvider adapts *tunnel.Pool (Kernel OpenVPN + Userland SSTP) to EgressProvider.
type TunnelPoolProvider struct {
	pool *tunnel.Pool
}

func NewTunnelPoolProvider(pool *tunnel.Pool) *TunnelPoolProvider {
	return &TunnelPoolProvider{pool: pool}
}

func (p *TunnelPoolProvider) Name() string { return "vpngate" }

func (p *TunnelPoolProvider) toEndpoint(t *tunnel.Tunnel) EgressEndpoint {
	country := ""
	if t.Node != nil {
		country = t.Node.CountryShort
	}
	tunRef := t
	return EgressEndpoint{
		ID:        t.ID,
		Provider:  p.Name(),
		Name:      t.DevName,
		Country:   country,
		LatencyMs: t.LatencyMs,
		Healthy:   t.IsHealthy() && t.IsAvailable(),
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialTunnelTarget(ctx, tunRef, network, addr)
		},
		OpenPacketConn: t.OpenPacketConn,
		OnSuccess:      tunRef.RecordSuccess,
		OnFailure:      tunRef.RecordFailure,
	}
}

func (p *TunnelPoolProvider) ListEndpoints() []EgressEndpoint {
	if p == nil || p.pool == nil {
		return nil
	}
	tuns := p.pool.ListTunnels()
	res := make([]EgressEndpoint, 0, len(tuns))
	for _, snap := range tuns {
		if live := p.pool.GetTunnel(snap.ID); live != nil {
			res = append(res, p.toEndpoint(live))
		}
	}
	return res
}

func (p *TunnelPoolProvider) GetEndpoint(id string) *EgressEndpoint {
	if p == nil || p.pool == nil || id == "" {
		return nil
	}
	live := p.pool.GetTunnel(id)
	if live == nil || live.IsProbe {
		return nil
	}
	ep := p.toEndpoint(live)
	return &ep
}

// CustomProxyProvider adapts *CustomProxyManager to EgressProvider.
type CustomProxyProvider struct {
	mgr *CustomProxyManager
}

func NewCustomProxyProvider(mgr *CustomProxyManager) *CustomProxyProvider {
	return &CustomProxyProvider{mgr: mgr}
}

func (p *CustomProxyProvider) Name() string { return "custom_proxy" }

func (p *CustomProxyProvider) toEndpoint(cp *CustomProxy) EgressEndpoint {
	cpRef := cp
	name := cp.Tag
	if name == "" {
		name = cp.ID
	}
	return EgressEndpoint{
		ID:        cp.ID,
		Provider:  p.Name(),
		Name:      name,
		LatencyMs: cp.LatencyMs,
		Healthy:   cp.Enabled && cp.Healthy,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return cpRef.DialContext(ctx, network, addr)
		},
	}
}

func (p *CustomProxyProvider) ListEndpoints() []EgressEndpoint {
	if p == nil || p.mgr == nil {
		return nil
	}
	items := p.mgr.List()
	res := make([]EgressEndpoint, 0, len(items))
	for _, cp := range items {
		if cp != nil {
			res = append(res, p.toEndpoint(cp))
		}
	}
	return res
}

func (p *CustomProxyProvider) GetEndpoint(id string) *EgressEndpoint {
	if p == nil || p.mgr == nil || id == "" {
		return nil
	}
	cp := p.mgr.Get(id)
	if cp == nil {
		return nil
	}
	ep := p.toEndpoint(cp)
	return &ep
}
