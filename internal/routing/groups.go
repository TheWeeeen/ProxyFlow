package routing

import (
	"slices"
	"time"

	"proxyflow/internal/domain"
)

func GroupMembership(now time.Time, groups []domain.Group, nodes []domain.Server, quality map[string]Quality) map[string]map[string]string {
	result := make(map[string]map[string]string, len(groups))
	children := make(map[string][]string, len(groups))
	for _, group := range groups {
		members := make(map[string]string)
		result[group.Name] = members
		children[group.Parent] = append(children[group.Parent], group.Name)
		for _, node := range nodes {
			if slices.Contains(group.Nodes, node.ID) {
				members[node.ID] = "Выбран вручную"
			} else if group.Dynamic && matchesGroup(now, group, node, quality[node.ID]) {
				members[node.ID] = "Соответствует фильтрам"
			}
		}
	}
	var collect func(string)
	collect = func(name string) {
		for _, child := range children[name] {
			collect(child)
			for id := range result[child] {
				if result[name][id] == "" {
					result[name][id] = "Подгруппа «" + child + "»"
				}
			}
		}
	}
	for _, root := range children[""] {
		collect(root)
	}
	return result
}

func matchesGroup(now time.Time, group domain.Group, node domain.Server, q Quality) bool {
	p := group.Filter
	return (!group.Working || routeReady(now, q, false)) &&
		(p.Protocol == "" || p.Protocol == node.Type) &&
		(p.Country == "" || p.Country == q.Country) &&
		(p.Source == "" || slices.Contains(node.Sources, p.Source)) &&
		(p.Service == "" || (!q.At.IsZero() && now.Sub(q.At) <= Freshness && q.Services[p.Service] >= 200 && q.Services[p.Service] < 400)) &&
		(p.MaxLatencyMS == 0 || (q.Latency > 0 && q.Latency <= p.MaxLatencyMS)) &&
		q.Down >= p.MinMbps && q.Success >= p.MinSuccess
}
