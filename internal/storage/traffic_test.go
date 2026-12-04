package storage

import (
	"context"
	"proxyflow/internal/domain"
	"testing"
)

func TestTrafficPersistenceAndProfileReferences(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	p := domain.Profile{Name: "test", Address: "127.0.0.1", Port: 1080, Type: "mixed", Policy: domain.Policy{Mode: "smart"}}
	if err := store.SaveProfile(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	config := domain.TrafficConfig{Enabled: true, Rules: []domain.TrafficRule{{Kind: "domain-suffix", Value: "youtube.com", Profile: p.Name}}}
	if err := store.SaveTraffic(ctx, config); err != nil {
		t.Fatal(err)
	}
	config.Rules[0].Profile = "missing"
	if err := store.SaveTraffic(ctx, config); err == nil {
		t.Fatal("missing profile accepted")
	}
	if err := store.Remove(ctx, "profile", p.Name); err == nil {
		t.Fatal("referenced profile deleted")
	}
	store.Close()
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	got, err := store.Snapshot(ctx)
	if err != nil || !got.Traffic.Enabled || got.Traffic.Rules[0].Profile != p.Name {
		t.Fatalf("persistence: %+v %v", got.Traffic, err)
	}
	if err := store.SaveTraffic(ctx, domain.TrafficConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(ctx, "profile", p.Name); err != nil {
		t.Fatal(err)
	}
}
