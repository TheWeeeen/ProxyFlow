package routing

import (
	"math"
	"proxyflow/internal/domain"
	"slices"
	"sort"
	"time"
)

const (
	Hold      = 45 * time.Second
	Margin    = 0.12
	Freshness = 3 * time.Minute
)

type Quality struct {
	HTTPSAt           time.Time
	At                time.Time
	RecoveryAt        time.Time
	Success           float64
	Latency, Down, Up float64
	Failures          int
	LastOK            bool
	Country           string
	Services          map[string]int
}

func Aggregate(history []domain.Observation) map[string]Quality {
	out := make(map[string]Quality)
	for _, sample := range history {
		q := out[sample.ServerID]
		success := 0.0
		if sample.OK {
			success = 1
			if sample.HTTPS {
				q.HTTPSAt = sample.At
			}
			q.Failures = 0
			q.RecoveryAt = time.Time{}
			q.Latency = average(q.Latency, sample.LatencyMS)
		} else {
			q.Failures++
			if q.Failures >= 2 {
				q.RecoveryAt = sample.At.Add(15 * time.Second)
			}
		}
		q.Down = average(q.Down, sample.DownMbps)
		q.Up = average(q.Up, sample.UpMbps)
		if q.At.IsZero() {
			q.Success = success
		} else {
			q.Success = 0.25*success + 0.75*q.Success
		}
		q.At = sample.At
		q.LastOK = sample.OK
		if sample.Country != "" {
			q.Country = sample.Country
		}
		if sample.Services != nil {
			q.Services = sample.Services
		}
		out[sample.ServerID] = q
	}
	return out
}

func average(old, value float64) float64 {
	if value <= 0 {
		return old
	}
	if old <= 0 {
		return value
	}
	return 0.25*value + 0.75*old
}

func Decide(now time.Time, p domain.Profile, servers []domain.Server, qualities map[string]Quality, previous domain.Decision) domain.Decision {
	d := domain.Decision{Profile: p.Name, Mode: p.Policy.Mode, Since: previous.Since}
	if !p.Policy.Automatic() {
		d.Mode = "manual"
		for _, node := range servers {
			if node.ID != p.ServerID {
				continue
			}
			q := qualities[node.ID]
			if !node.PublicOnly || (p.Policy.AllowPublic && recentHTTPS(now, q) && routeReady(now, q, node.ID == previous.Selected)) {
				d.Selected = node.ID
			}
			break
		}
		if d.Selected != previous.Selected {
			d.Since = now
		}
		return d
	}
	type ranked struct {
		id       string
		score    float64
		position int
	}
	eligible := make([]ranked, 0, len(servers))
	for _, node := range servers {
		q := qualities[node.ID]
		position := slices.Index(p.Policy.Candidates, node.ID)
		if (node.PublicOnly && (!p.Policy.AllowPublic || !recentHTTPS(now, q))) || (len(p.Policy.Candidates) > 0 && position < 0) ||
			(p.Policy.Protocol != "" && p.Policy.Protocol != node.Type) ||
			(p.Policy.Source != "" && !slices.Contains(node.Sources, p.Policy.Source)) ||
			(p.Policy.Country != "" && p.Policy.Country != q.Country) ||
			(p.Policy.Service != "" && (q.Services[p.Policy.Service] < 200 || q.Services[p.Policy.Service] >= 400)) {
			continue
		}
		if !routeReady(now, q, node.ID == previous.Selected) || q.Success < p.Policy.MinSuccess ||
			(p.Policy.MaxLatencyMS > 0 && (q.Latency <= 0 || q.Latency > p.Policy.MaxLatencyMS)) || q.Down < p.Policy.MinMbps {
			continue
		}
		if p.Policy.Mode == "fastest" && q.Down <= 0 && q.Up <= 0 {
			continue
		}
		eligible = append(eligible, ranked{node.ID, score(p.Policy, node, q), position})
	}
	sort.Slice(eligible, func(i, j int) bool {
		a, b := eligible[i], eligible[j]
		if p.Policy.Mode == "failover" && a.position != b.position {
			return a.position < b.position
		}
		if a.score != b.score {
			return a.score > b.score
		}
		return a.id < b.id
	})
	if len(eligible) > 0 {
		d.Reserves = make([]string, 0, len(eligible)-1)
		best := eligible[0]
		d.Selected = best.id
		for _, candidate := range eligible {
			if candidate.id == previous.Selected && (now.Sub(previous.Since) < Hold || (p.Policy.Mode != "failover" && best.score-candidate.score < Margin)) {
				d.Selected = candidate.id
			}
		}
		for _, candidate := range eligible {
			if candidate.id != d.Selected {
				d.Reserves = append(d.Reserves, candidate.id)
			}
		}
	}
	if d.Selected != previous.Selected || d.Since.IsZero() {
		d.Since = now
	}
	return d
}

func recentHTTPS(now time.Time, q Quality) bool {
	return !q.HTTPSAt.IsZero() && now.Sub(q.HTTPSAt) <= Freshness
}

func routeReady(now time.Time, q Quality, active bool) bool {
	return !q.At.IsZero() && now.Sub(q.At) <= Freshness && !now.Before(q.RecoveryAt) && q.Failures < 2 && (q.LastOK || active)
}

func score(p domain.Policy, s domain.Server, q Quality) float64 {
	latency := 0.0
	if q.Latency > 0 {
		latency = 1 / (1 + q.Latency/150)
	}
	speed := (math.Min(q.Down/30, 1) + math.Min(q.Up/10, 1)) / 2
	switch p.Mode {
	case "fastest":
		return speed
	case "low-latency":
		return latency
	case "stable":
		return q.Success
	}
	trust := 1.0
	if s.PublicOnly {
		trust = 0
	}
	service := 0.0
	if len(q.Services) > 0 {
		for _, status := range q.Services {
			if status >= 200 && status < 400 {
				service++
			}
		}
		service /= float64(len(q.Services))
	}
	values := map[string]float64{"speed": speed, "latency": latency, "stability": q.Success, "availability": 1 / float64(1+q.Failures), "trust": trust, "service": service}
	weights := p.Weights
	if len(weights) == 0 {
		weights = map[string]float64{"speed": 2, "latency": 2, "stability": 4, "availability": 2, "trust": 1, "service": 1}
	}
	var total, value float64
	for _, key := range []string{"speed", "latency", "stability", "availability", "trust", "service"} {
		total += weights[key]
		value += values[key] * weights[key]
	}
	if total == 0 {
		return 0
	}
	return value / total
}
