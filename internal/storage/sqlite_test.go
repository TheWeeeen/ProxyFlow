package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"proxyflow/internal/domain"
	"proxyflow/internal/subscriptions"
)

func TestInventoryTransactions(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "data with spaces")
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	nodes, err := subscriptions.Parse([]byte("http://a.invalid:8080\nhttp://b.invalid:8080"))
	if err != nil {
		t.Fatal(err)
	}
	source := domain.Subscription{Name: "example", URL: "https://example.invalid/subscription", Interval: time.Hour}
	id, err := store.Import(ctx, source, nodes)
	if err != nil {
		t.Fatal(err)
	}
	profile := domain.Profile{Name: "http", Address: "127.0.0.1", Port: 8080, Type: "http", ServerID: nodes[0].ID, Enabled: true}
	broken := profile
	broken.ServerID = "missing"
	if err := store.SaveProfile(ctx, broken, false); err == nil {
		t.Fatal("foreign key was not enforced")
	}
	if err := store.SaveProfile(ctx, profile, false); err != nil {
		t.Fatal(err)
	}
	items, err := store.Subscriptions(ctx)
	if err != nil || len(items) != 1 || items[0].ID != id {
		t.Fatalf("subscriptions: %v %v", items, err)
	}
	if _, err := store.Import(ctx, items[0], nodes[1:]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Import(ctx, items[0], nodes); err == nil {
		t.Fatal("stale refresh overwrote committed inventory")
	}
	inventory, err := store.Snapshot(ctx)
	if err != nil || len(inventory.Servers) != 2 {
		t.Fatal("refresh dropped a server still referenced by a profile", err)
	}
	if err := store.Remove(ctx, "profile", profile.Name); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err = store.Snapshot(ctx)
	if err != nil || len(inventory.Servers) != 1 || inventory.Servers[0].ID != nodes[1].ID {
		t.Fatal("last committed subscription did not persist", err)
	}
}
