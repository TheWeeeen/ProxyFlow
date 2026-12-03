package supervisor

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/storage"
	"proxyflow/internal/subscriptions"
)

func TestRejectedSubscriptionRefreshRestoresPreviousInventory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "proxyflow")
	store, err := storage.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	nodes, err := subscriptions.Parse([]byte("http://one.invalid:1111\nhttp://two.invalid:2222"))
	if err != nil {
		t.Fatal(err)
	}
	source := domain.Subscription{Name: "fixture", URL: "https://fixture.invalid/list", Interval: time.Hour}
	id, err := store.Import(ctx, source, nodes[:1])
	if err != nil {
		t.Fatal(err)
	}
	engine := &refreshEngine{reject: nodes[1].ID}
	done := make(chan error, 1)
	go func() { done <- Run(ctx, dir, application.Service{Store: store}, engine) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, ctx, func() bool { return engine.Healthy(ctx) })
	readSource := func() domain.Subscription {
		sources, err := store.Subscriptions(ctx)
		if err != nil || len(sources) != 1 {
			t.Fatalf("reading source: %v, %v", sources, err)
		}
		return sources[0]
	}
	previous := readSource()
	previous.StageRefresh = true
	if _, err := store.Import(ctx, previous, nodes[1:]); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, func() bool {
		source := readSource()
		return !source.Pending && source.LastError
	})
	inventory, err := store.Snapshot(ctx)
	if err != nil || len(inventory.Servers) != 1 || inventory.Servers[0].ID != nodes[0].ID || len(inventory.SourceRevisions) != 0 {
		t.Fatalf("previous inventory not restored: %v, %v", inventory.Servers, err)
	}
	rolledBack := readSource()
	if rolledBack.ID != id || rolledBack.Updated != previous.Updated || rolledBack.LastAttempt == 0 {
		t.Fatalf("incorrect refresh metadata: %+v", rolledBack)
	}
	if _, err := store.Import(ctx, previous, nodes[1:]); err == nil {
		t.Fatal("stale import could replace committed state")
	}
	engine.accept()
	rolledBack.StageRefresh = true
	if _, err := store.Import(ctx, rolledBack, nodes[1:]); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, func() bool {
		source := readSource()
		return !source.Pending && !source.LastError && source.Updated > previous.Updated
	})
	inventory, err = store.Snapshot(ctx)
	if err != nil || len(inventory.Servers) != 1 || inventory.Servers[0].ID != nodes[1].ID {
		t.Fatalf("successful refresh not published: %v, %v", inventory.Servers, err)
	}
}

func waitFor(t *testing.T, ctx context.Context, condition func() bool) {
	t.Helper()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick.C:
		}
	}
}

type refreshEngine struct {
	mu      sync.Mutex
	reject  string
	running bool
}

func (e *refreshEngine) Apply(_ context.Context, inventory domain.Inventory) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, node := range inventory.Servers {
		if node.ID == e.reject {
			return errors.New("fixture rejected updated composition")
		}
	}
	e.running = true
	return nil
}

func (e *refreshEngine) Healthy(context.Context) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

func (e *refreshEngine) accept() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reject = ""
}

func (e *refreshEngine) Close() {}
