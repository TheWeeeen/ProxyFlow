package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"sync"
	"time"

	"proxyflow/internal/domain"
	"proxyflow/internal/subscriptions"
)

// PinNodes resolves and pins public subscription endpoints before they can be probed.
func PinNodes(ctx context.Context, nodes []domain.Server) ([]domain.Server, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cache := make(map[string][]netip.Addr)
	dedup := make(map[string]bool)
	out := make([]domain.Server, 0, len(nodes))
	for start := 0; start < len(nodes); start += 128 {
		batch := nodes[start:min(start+128, len(nodes))]
		resolveBatch(ctx, batch, cache)
		for _, node := range batch {
			var config map[string]any
			if json.Unmarshal(node.Config, &config) != nil {
				continue
			}
			host, _ := config["server"].(string)

			ips := cache[host]
			if len(ips) == 0 {
				continue
			}
			if net.ParseIP(host) == nil {
				switch node.Type {
				case "vless", "vmess":
					if tls, _ := config["tls"].(bool); tls && config["servername"] == nil {
						config["servername"] = host
					}
				case "http", "socks5":
					if tls, _ := config["tls"].(bool); tls && config["sni"] == nil {
						config["sni"] = host
					}
				case "trojan", "hysteria2", "tuic", "anytls":
					if config["sni"] == nil {
						config["sni"] = host
					}
				}
			}
			config["server"] = ips[0].Unmap().String()
			data, err := json.Marshal(config)
			if err != nil {
				continue
			}
			id := fmt.Sprintf("%x", sha256.Sum256(data))
			if !dedup[id] {
				dedup[id] = true
				out = append(out, domain.Server{ID: id, Name: node.Type + "-" + id[:12], Type: node.Type, Config: data})
			}
		}
	}
	if ctx.Err() != nil {
		return nil, errors.New("проверка публичных узлов завершилась по тайм-ауту")
	}
	if len(out) == 0 {
		return nil, errors.New("в источнике нет узлов с публичным адресом")
	}
	return out, nil
}

func resolveBatch(ctx context.Context, nodes []domain.Server, cache map[string][]netip.Addr) {
	var hosts []string
	for _, node := range nodes {
		var config struct {
			Host string `json:"server"`
		}
		if json.Unmarshal(node.Config, &config) != nil || config.Host == "" {
			continue
		}
		if _, known := cache[config.Host]; !known {
			cache[config.Host] = nil
			hosts = append(hosts, config.Host)
		}
	}
	var workers sync.WaitGroup
	var mu sync.Mutex
	for offset := range min(8, len(hosts)) {
		workers.Go(func() {
			for i := offset; i < len(hosts) && ctx.Err() == nil; i += 8 {
				host := hosts[i]
				lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
				ips, err := subscriptions.PublicIPs(lookup, host)
				cancel()
				if err != nil {
					continue
				}
				sort.Slice(ips, func(i, j int) bool {
					if ips[i].Is4() != ips[j].Is4() {
						return ips[i].Is4()
					}
					return ips[i].Less(ips[j])
				})
				mu.Lock()
				cache[host] = ips
				mu.Unlock()
			}
		})
	}
	workers.Wait()
}
