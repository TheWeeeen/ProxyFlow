package supervisor

import (
	"context"
	"slices"
	"sync"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/routing"
)

type probeState struct {
	mu      sync.Mutex
	current []string
}

func (p *probeState) replace(ids []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current = ids
}

func (p *probeState) active() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.current)
}

type probeJob struct {
	IDs  []string `json:"ids"`
	Full bool     `json:"full"`
}

func runProbes(ctx context.Context, app application.Service, engine domain.ProbeEngine, task probeJob, progress *probeState) {
	progress.replace(task.IDs)
	defer progress.replace(nil)
	ids := make(chan string)
	var workers sync.WaitGroup
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for id := range ids {
				if ctx.Err() != nil {
					return
				}
				timeout := 4 * time.Second
				if task.Full {
					timeout = 12 * time.Second
				}
				probeCtx, cancel := context.WithTimeout(ctx, timeout)
				sample := engine.Probe(probeCtx, id, task.Full)
				cancel()
				if ctx.Err() == nil {
					_ = app.Store.Record(ctx, sample)
				}
			}
		}()
	}
	defer workers.Wait()
	defer close(ids)
	for _, id := range task.IDs {
		select {
		case ids <- id:
		case <-ctx.Done():
			return
		}
	}
}

func probeLoop(ctx context.Context, app application.Service, engine domain.ProbeEngine, jobs <-chan probeJob, progress *probeState, active func() []string) {
	light := time.NewTicker(8 * time.Second)
	defer light.Stop()
	full := time.NewTicker(5 * time.Minute)
	defer full.Stop()
	lightCursor, fullCursor := 0, 0
	periodic := func(detailed bool) {
		inventory, err := app.Store.Snapshot(ctx)
		if err != nil {
			return
		}
		var automatic bool
		for _, p := range inventory.Profiles {
			if p.Enabled && p.Policy.Automatic() {
				automatic = true
				break
			}
		}
		ids := make([]string, 0)
		for _, node := range inventory.Servers {
			if node.PublicOnly || automatic {
				ids = append(ids, node.ID)
			}
		}
		if len(ids) == 0 {
			return
		}
		cursor := &lightCursor
		if detailed {
			cursor = &fullCursor
		}
		selected := make([]string, 0, min(len(ids), 16))
		if !detailed {
			for _, id := range active() {
				if len(selected) >= 8 {
					break
				}
				if slices.Contains(ids, id) && !slices.Contains(selected, id) {
					selected = append(selected, id)
				}
			}
		}
		for len(selected) < cap(selected) {
			id := ids[*cursor%len(ids)]
			*cursor++
			if !slices.Contains(selected, id) {
				selected = append(selected, id)
			}
		}
		if !detailed {
			history, err := app.Store.History(ctx, time.Now().Add(-20*time.Minute), 12000)
			if err != nil {
				return
			}
			quality := routing.Aggregate(history)
			for _, id := range selected {
				// Bootstrap metadata for every new batch, including dynamic categories.
				if quality[id].Services == nil {
					detailed = true
					break
				}
			}
		}
		runProbes(ctx, app, engine, probeJob{selected, detailed}, progress)
	}
	periodic(false)
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-jobs:
			runProbes(ctx, app, engine, j, progress)
		case <-light.C:
			periodic(false)
		case <-full.C:
			periodic(true)
			_ = app.Store.PruneHistory(ctx, time.Now().Add(-7*24*time.Hour))
		}
	}
}

func buildRoutes(now time.Time, inventory *domain.Inventory, quality map[string]routing.Quality, previous map[string]domain.Decision) map[string]domain.Decision {
	result := make(map[string]domain.Decision, len(inventory.Profiles))
	inventory.Routes = make(map[string][]string)
	membership := routing.GroupMembership(now, inventory.Groups, inventory.Servers, quality)
	for _, profile := range inventory.Profiles {
		if !profile.Enabled {
			continue
		}
		nodes := inventory.Servers
		if profile.Policy.Automatic() && len(profile.Policy.Groups) > 0 {
			nodes = nil
			for _, node := range inventory.Servers {
				for _, group := range profile.Policy.Groups {
					if membership[group][node.ID] != "" {
						nodes = append(nodes, node)
						break
					}
				}
			}
		}
		d := routing.Decide(now, profile, nodes, quality, previous[profile.Name])
		result[profile.Name] = d
		if d.Selected != "" {
			ids := []string{d.Selected}
			if profile.Policy.Mode == "load-balance" {
				ids = append(ids, d.Reserves...)
			}
			inventory.Routes[profile.Name] = ids
		}
	}
	return result
}
