package storage

import (
	"context"
	"proxyflow/internal/domain"
	"testing"
)

func TestReferencedCategoryCannotDisappear(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveGroup(ctx, domain.Group{Name: "Germany", Dynamic: true, Filter: domain.Policy{Country: "DE"}}); err != nil {
		t.Fatal(err)
	}
	p := domain.Profile{Name: "browser", Address: "127.0.0.1", Port: 1080, Type: "mixed", Enabled: true, Policy: domain.Policy{Mode: "smart", Groups: []string{"Germany"}}}
	if err := store.SaveProfile(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveGroup(ctx, "Germany"); err == nil {
		t.Fatal("referenced group deleted")
	}
	if err := store.Remove(ctx, "profile", p.Name); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveGroup(ctx, "Germany"); err != nil {
		t.Fatal(err)
	}
}
