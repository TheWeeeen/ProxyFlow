package supervisor

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/storage"
	"strings"
	"testing"
	"time"
)

func TestTrafficAPIPermissionAndDisable(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveProfile(ctx, domain.Profile{Name: "test", Address: "127.0.0.1", Port: 1080, Type: "mixed", Policy: domain.Policy{Mode: "smart"}}, false); err != nil {
		t.Fatal(err)
	}
	app := application.Service{Store: store, CheckTrafficPermission: func() error { return errors.New("needs admin") }}
	mux := http.NewServeMux()
	registerTrafficAPI(mux, app, &eventLog{})
	for _, tc := range []struct {
		enabled string
		status  int
	}{{"true", 422}, {"false", 204}} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("PUT", "/api/traffic", strings.NewReader(`{"enabled":`+tc.enabled+`,"rules":[{"kind":"domain","value":"test.invalid","profile":"test"}]}`)))
		if response.Code != tc.status {
			t.Fatalf("got %d %s", response.Code, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("GET", "/api/traffic", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "needs admin") || !strings.Contains(response.Body.String(), "Discord.exe") {
		t.Fatal(response.Body.String())
	}
}

type trafficCaptureEngine struct {
	refreshEngine
	applied chan domain.Inventory
}

type recoveringTrafficEngine struct {
	refreshEngine
	ready    bool
	applies  int
	profiles int
}

func (e *recoveringTrafficEngine) Apply(_ context.Context, inventory domain.Inventory) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running, e.ready = true, true
	e.applies++
	e.profiles = len(inventory.Profiles)
	return nil
}

func (e *recoveringTrafficEngine) TrafficReady() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ready
}

func TestMissingTrafficAdapterTriggersReapply(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	dir := t.TempDir()
	store, err := storage.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveProfile(ctx, domain.Profile{Name: "test", Address: "127.0.0.1", Port: port, Type: "mixed", Enabled: true, Policy: domain.Policy{Mode: "smart"}}, false); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveTraffic(ctx, domain.TrafficConfig{Enabled: true, Rules: []domain.TrafficRule{{Kind: "domain", Value: "test.invalid", Profile: "test"}}}); err != nil {
		t.Fatal(err)
	}
	engine := &recoveringTrafficEngine{}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, dir, application.Service{Store: store, CheckTrafficPermission: func() error { return nil }}, engine)
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, ctx, func() bool { status, err := Contact(ctx, dir, false); return err == nil && status.TrafficActive })
	// Simulate the existing local port remaining bound while its TUN disappears.
	listener, err = net.Listen("tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	engine.mu.Lock()
	engine.ready = false
	engine.mu.Unlock()
	if !engine.Healthy(ctx) || runtimeHealthy(ctx, engine, true) {
		t.Fatal("controller health hid a missing adapter")
	}
	waitFor(t, ctx, func() bool { engine.mu.Lock(); defer engine.mu.Unlock(); return engine.applies >= 2 && engine.ready })
	engine.mu.Lock()
	profiles := engine.profiles
	engine.mu.Unlock()
	if profiles != 1 {
		t.Fatal("adapter recovery discarded an existing local proxy")
	}
}

func (e *trafficCaptureEngine) Apply(ctx context.Context, inventory domain.Inventory) error {
	select {
	case e.applied <- inventory:
	default:
	}
	return e.refreshEngine.Apply(ctx, inventory)
}

func TestSavedTrafficWithoutPrivilegesKeepsLocalEngineAvailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	dir := t.TempDir()
	store, err := storage.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveProfile(ctx, domain.Profile{Name: "test", Address: "127.0.0.1", Port: 1080, Type: "mixed", Policy: domain.Policy{Mode: "smart"}}, false); err != nil {
		t.Fatal(err)
	}
	config := domain.TrafficConfig{Enabled: true, Rules: []domain.TrafficRule{{Kind: "domain", Value: "test.invalid", Profile: "test"}}}
	if err := store.SaveTraffic(ctx, config); err != nil {
		t.Fatal(err)
	}
	engine := &trafficCaptureEngine{applied: make(chan domain.Inventory, 4)}
	app := application.Service{Store: store, CheckTrafficPermission: func() error { return errors.New("needs admin") }}
	done := make(chan error, 1)
	go func() { done <- Run(ctx, dir, app, engine) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, ctx, func() bool {
		status, err := Contact(ctx, dir, false)
		return err == nil && status.Healthy && !status.TrafficActive && status.TrafficError == "needs admin"
	})
	select {
	case applied := <-engine.applied:
		if applied.Traffic.Enabled {
			t.Fatal("privilege check bypassed")
		}
	default:
		t.Fatal("local engine not applied")
	}
	snapshot, err := store.Snapshot(ctx)
	if err != nil || !snapshot.Traffic.Enabled {
		t.Fatal("saved preference lost", err)
	}
}
