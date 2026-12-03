package routing

import (
	"proxyflow/internal/domain"
	"testing"
	"time"
)

func TestServiceCategoryRoutesOnlyThroughMatchingNodes(t *testing.T) {
	now := time.Now()
	nodes := []domain.Server{{ID: "ok", Type: "vless"}, {ID: "blocked", Type: "vless"}, {ID: "unknown", Type: "vless"}}
	q := map[string]Quality{
		"ok":      {At: now, LastOK: true, Success: 1, Country: "DE", Down: 20, Services: map[string]int{"github": 200}},
		"blocked": {At: now, LastOK: true, Success: 1, Country: "DE", Down: 40, Services: map[string]int{"github": 403}},
	}
	group := domain.Group{Name: "Germany GitHub", Dynamic: true, Working: true, Filter: domain.Policy{Country: "DE", Service: "github", MinMbps: 5}}
	membership := GroupMembership(now, []domain.Group{group, {Name: "All", Dynamic: false}, {Name: "Child", Parent: "All", Nodes: []string{"ok"}}}, nodes, q)
	if len(membership[group.Name]) != 1 || membership[group.Name]["ok"] == "" {
		t.Fatalf("service filter ignored: %v", membership)
	}
	if membership["All"]["ok"] == "" {
		t.Fatal("child group not included")
	}
	if len(GroupMembership(now.Add(Freshness+time.Second), []domain.Group{group}, nodes, q)[group.Name]) != 0 {
		t.Fatal("stale service evidence was accepted")
	}
}
