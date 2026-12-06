package proxy

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
)

type stubProvider struct {
	name      string
	endpoints map[string]EgressEndpoint
}

func (s *stubProvider) Name() string { return s.name }
func (s *stubProvider) ListEndpoints() []EgressEndpoint {
	out := make([]EgressEndpoint, 0, len(s.endpoints))
	for _, ep := range s.endpoints {
		out = append(out, ep)
	}
	return out
}
func (s *stubProvider) GetEndpoint(id string) *EgressEndpoint {
	ep, ok := s.endpoints[id]
	if !ok {
		return nil
	}
	return &ep
}

func TestEgressRegistryOrderingAndBoundedFailover(t *testing.T) {
	reg := NewEgressRegistry()

	var attempts []string
	var failCalls, okCalls int

	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	defer clientConn.Close()

	reg.Register(&stubProvider{
		name: "custom_proxy",
		endpoints: map[string]EgressEndpoint{
			"fast-broken": {
				ID:        "fast-broken",
				Provider:  "custom_proxy",
				LatencyMs: 12,
				Healthy:   true,
				DialContext: func(context.Context, string, string) (net.Conn, error) {
					attempts = append(attempts, "fast-broken")
					return nil, errors.New("upstream refused")
				},
				OnFailure: func() { failCalls++ },
			},
			"mid-healthy": {
				ID:        "mid-healthy",
				Provider:  "custom_proxy",
				LatencyMs: 45,
				Healthy:   true,
				DialContext: func(context.Context, string, string) (net.Conn, error) {
					attempts = append(attempts, "mid-healthy")
					return clientConn, nil
				},
				OnSuccess: func() { okCalls++ },
			},
			"disabled": {
				ID:        "disabled",
				Provider:  "custom_proxy",
				LatencyMs: 5,
				Healthy:   false,
				DialContext: func(context.Context, string, string) (net.Conn, error) {
					t.Fatal("unhealthy endpoint must never be dialed")
					return nil, nil
				},
			},
		},
	})

	resolved := reg.ResolveByIDs("custom_proxy", []string{"mid-healthy", "disabled", "fast-broken"})
	if len(resolved) != 2 {
		t.Fatalf("expected 2 healthy endpoints, got %d", len(resolved))
	}

	var rr atomic.Uint64
	ordered := OrderEndpoints(resolved, PolicyLeastRTT, &rr)
	if ordered[0].ID != "fast-broken" || ordered[1].ID != "mid-healthy" {
		t.Fatalf("expected least_rtt order [fast-broken, mid-healthy], got [%s, %s]", ordered[0].ID, ordered[1].ID)
	}

	dialer := DialEndpointsWithFailover(ordered, 3)
	conn, err := dialer(context.Background(), "tcp", "example.com:443")
	if err != nil || conn != clientConn {
		t.Fatalf("expected failover to mid-healthy, got conn=%v err=%v", conn, err)
	}
	if len(attempts) != 2 || attempts[0] != "fast-broken" || attempts[1] != "mid-healthy" {
		t.Fatalf("unexpected attempt order: %v", attempts)
	}
	if failCalls != 1 || okCalls != 1 {
		t.Fatalf("expected failCalls=1 okCalls=1, got fail=%d ok=%d", failCalls, okCalls)
	}

	// Verify round-robin advances starting index on successive selections.
	rr1 := OrderEndpoints(resolved, PolicyRoundRobin, &rr)
	rr2 := OrderEndpoints(resolved, PolicyRoundRobin, &rr)
	if rr1[0].ID == rr2[0].ID {
		t.Fatalf("expected round-robin to alternate primary endpoint, got %s twice", rr1[0].ID)
	}

	// Verify fail-closed when all bound endpoints fail.
	allBroken := DialEndpointsWithFailover([]EgressEndpoint{ordered[0]}, 3)
	if _, err := allBroken(context.Background(), "tcp", "example.com:443"); err == nil {
		t.Fatal("expected fail-closed error when all bound endpoints fail")
	}
}
