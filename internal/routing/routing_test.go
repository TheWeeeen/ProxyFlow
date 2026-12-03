package routing

import (
	"fmt"
	"proxyflow/internal/domain"
	"testing"
	"time"
)

func TestSwitchingAndRejection(t *testing.T) {
	start := time.Now()
	profile := domain.Profile{Name: "p", Policy: domain.Policy{Mode: "low-latency"}}
	nodes := []domain.Server{{ID: "a"}, {ID: "b"}, {ID: "public", PublicOnly: true}}
	q := map[string]Quality{
		"a":      {At: start, LastOK: true, Success: 1, Latency: 50},
		"b":      {At: start, LastOK: true, Success: 1, Latency: 60},
		"public": {At: start, LastOK: true, Success: 1, Latency: 1},
	}
	first := Decide(start, profile, nodes, q, domain.Decision{})
	if first.Selected != "a" {
		t.Fatal(first)
	}
	if d := Decide(start.Add(Hold+time.Second), profile, nodes, q, first); d.Selected != "a" {
		t.Fatal("margin", d)
	}
	q["a"] = Quality{At: start, LastOK: true, Success: 1, Latency: 650}
	if d := Decide(start.Add(time.Second), profile, nodes, q, first); d.Selected != "a" {
		t.Fatal("hold", d)
	}
	if d := Decide(start.Add(Hold+time.Second), profile, nodes, q, first); d.Selected != "b" {
		t.Fatal("better route", d)
	}
	q["a"] = Quality{At: start, Failures: 2, RecoveryAt: start.Add(15 * time.Second)}
	failed := Decide(start.Add(time.Second), profile, nodes, q, first)
	if failed.Selected != "b" {
		t.Fatal("failed route retained during hold", failed)
	}
	q["b"] = Quality{At: start, Failures: 2, RecoveryAt: start.Add(15 * time.Second)}
	if d := Decide(start.Add(2*time.Second), profile, nodes, q, failed); d.Selected != "" {
		t.Fatal("route not blocked", d)
	}
}

func TestStrategiesAndFilters(t *testing.T) {
	now := time.Now()
	nodes := []domain.Server{{ID: "a", Type: "ss", Sources: []string{"provider"}}, {ID: "b", Type: "vless"}}
	q := map[string]Quality{
		"a": {At: now, LastOK: true, Success: .8, Latency: 10, Down: 4, Up: 1, Country: "DE", Services: map[string]int{"github": 200}},
		"b": {At: now, LastOK: true, Success: 1, Latency: 200, Down: 20, Up: 5, Country: "US", Services: map[string]int{"github": 403}},
	}
	for _, tc := range []struct{ mode, want string }{{"fastest", "b"}, {"stable", "b"}, {"low-latency", "a"}, {"failover", "a"}, {"custom", "a"}, {"load-balance", "a"}} {
		p := domain.Profile{Name: "p", Policy: domain.Policy{Mode: tc.mode, Candidates: []string{"a", "b"}}}
		if tc.mode == "custom" || tc.mode == "load-balance" {
			p.Policy.Weights = map[string]float64{"latency": 1}
		}
		d := Decide(now, p, nodes, q, domain.Decision{})
		if d.Selected != tc.want || len(d.Reserves) != 1 {
			t.Errorf("%s: %+v", tc.mode, d)
		}
	}
	p := domain.Profile{Name: "p", Policy: domain.Policy{Mode: "smart", Country: "DE", Source: "provider", Protocol: "ss", Service: "github", MinMbps: 3, MaxLatencyMS: 20, MinSuccess: .75}}
	d := Decide(now, p, nodes, q, domain.Decision{})
	if d.Selected != "a" || len(d.Reserves) != 0 {
		t.Fatal(d)
	}
}

func TestPublicRouteNeedsHTTPSAndRecoversAfterFailures(t *testing.T) {
	now := time.Now()
	node := domain.Server{ID: "p", PublicOnly: true}
	for _, mode := range []string{"manual", "smart"} {
		p := domain.Profile{Name: mode, ServerID: node.ID, Policy: domain.Policy{Mode: mode, AllowPublic: true}}
		samples := []domain.Observation{{ServerID: node.ID, At: now, OK: true}}
		decide := func(prev domain.Decision) domain.Decision {
			return Decide(samples[len(samples)-1].At, p, []domain.Server{node}, Aggregate(samples), prev)
		}
		if d := decide(domain.Decision{}); d.Selected != "" {
			t.Fatalf("%s accepted a non-HTTPS probe", mode)
		}
		samples = append(samples, domain.Observation{ServerID: node.ID, At: now.Add(time.Second), OK: true, HTTPS: true})
		first := decide(domain.Decision{})
		if first.Selected != node.ID {
			t.Fatalf("%s rejected a successful HTTPS probe", mode)
		}
		samples = append(samples,
			domain.Observation{ServerID: node.ID, At: now.Add(2 * time.Second)},
			domain.Observation{ServerID: node.ID, At: now.Add(3 * time.Second)})
		failed := decide(first)
		if failed.Selected != "" {
			t.Fatalf("%s retained a node with two failures", mode)
		}
		samples = append(samples, domain.Observation{ServerID: node.ID, At: now.Add(4 * time.Second), OK: true, HTTPS: true})
		if d := decide(failed); d.Selected != node.ID {
			t.Fatalf("%s failed to recover after a successful HTTPS probe", mode)
		}
	}
}

func BenchmarkDecide10000(b *testing.B) {
	now := time.Now()
	nodes := make([]domain.Server, 10000)
	qualities := make(map[string]Quality, len(nodes))
	for i := range nodes {
		id := fmt.Sprintf("%05d", i)
		nodes[i].ID = id
		qualities[id] = Quality{At: now, LastOK: true, Success: 1, Latency: 10 + float64(i%500)}
	}
	profile := domain.Profile{Policy: domain.Policy{Mode: "smart"}}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = Decide(now, profile, nodes, qualities, domain.Decision{})
	}
}
