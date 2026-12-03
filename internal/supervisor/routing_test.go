package supervisor

import (
	"context"
	"testing"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/storage"
	"proxyflow/internal/subscriptions"
)

type recordingProbe struct{ full chan bool }

func (e recordingProbe) Probe(ctx context.Context, id string, full bool) domain.Observation {
	select {
	case e.full <- full:
	case <-ctx.Done():
	}
	return domain.Observation{ServerID: id, At: time.Now(), OK: true, Services: map[string]int{"github": 200}, Country: "DE", DownMbps: 20}
}

func TestGroupedSmartProfileBootstrapsFullMeasurements(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	store, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	nodes, err := subscriptions.Parse([]byte("http://fixture.invalid:1234"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Import(ctx, domain.Subscription{}, nodes); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveGroup(ctx, domain.Group{Name: "Germany GitHub", Dynamic: true, Filter: domain.Policy{Country: "DE", Service: "github", MinMbps: 5}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProfile(ctx, domain.Profile{Name: "browser", Address: "127.0.0.1", Port: 1080, Type: "mixed", Enabled: true, Policy: domain.Policy{Mode: "smart", Groups: []string{"Germany GitHub"}}}, false); err != nil {
		t.Fatal(err)
	}
	engine := recordingProbe{full: make(chan bool, 1)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		probeLoop(ctx, application.Service{Store: store}, engine, make(chan probeJob), &probeState{}, func() []string { return nil })
	}()
	defer func() { cancel(); <-done }()
	select {
	case full := <-engine.full:
		if !full {
			t.Fatal("group criteria did not trigger full measurements")
		}
	case <-ctx.Done():
		t.Fatal("initial measurements did not start")
	}
}
