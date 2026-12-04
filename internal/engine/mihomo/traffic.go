package mihomo

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"strings"

	"proxyflow/internal/domain"
)

func trafficDevice() string {
	if runtime.GOOS == "darwin" {
		return "utun233"
	}
	return "ProxyFlow"
}

func trafficInterfaceReady() bool {
	iface, err := net.InterfaceByName(trafficDevice())
	if err != nil || iface.Flags&net.FlagUp == 0 {
		return false
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return false
	}
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && prefix.Addr().String() == "198.18.0.1" {
			return true
		}
	}
	return false
}

// TrafficReady is separate from controller health: the API can keep responding
// after Windows removes or disables the virtual adapter.
func (e *Engine) TrafficReady() bool { return trafficInterfaceReady() }

// Every explicit listener has its own outbound. Only TUN uses these global rules.
func configureTraffic(config map[string]any, traffic domain.TrafficConfig, targets map[string]string) error {
	if !traffic.Enabled {
		return nil
	}
	traffic, err := domain.NormalizeTraffic(traffic)
	if err != nil {
		return err
	}
	rules := make([]string, 0, len(traffic.Rules)+1)
	groups := config["proxy-groups"].([]map[string]any)
	names := make(map[string]string)
	policy := make(map[string]any)
	for index, rule := range traffic.Rules {
		name := names[rule.Profile]
		if name == "" {
			sum := sha256.Sum256([]byte(rule.Profile))
			name = fmt.Sprintf("traffic-%x", sum[:12])
			names[rule.Profile] = name
			target := targets[rule.Profile]
			if target == "" {
				target = "REJECT"
			}
			groups = append(groups, map[string]any{"name": name, "type": "select", "proxies": []string{target}})
		}
		kind := strings.ToUpper(rule.Kind)
		if kind == "IP-CIDR" {
			if strings.Contains(rule.Value, ":") {
				kind = "IP-CIDR6"
			}
		}
		rules = append(rules, kind+","+rule.Value+","+name)
		if rule.Kind == "domain" || rule.Kind == "domain-suffix" {
			key := rule.Value
			if rule.Kind == "domain-suffix" {
				key = "+." + key
			}
			// DNS uses the most specific key, whereas traffic rules use first match.
			// A later, narrower domain must keep the earlier covering suffix's target.
			dnsTarget := name
			for _, earlier := range traffic.Rules[:index] {
				covers := earlier.Kind == "domain-suffix" && (rule.Value == earlier.Value || strings.HasSuffix(rule.Value, "."+earlier.Value))
				exact := rule.Kind == "domain" && earlier.Kind == "domain" && rule.Value == earlier.Value
				if covers || exact {
					dnsTarget = names[earlier.Profile]
					break
				}
			}
			if _, exists := policy[key]; !exists {
				policy[key] = "https://1.1.1.1/dns-query#" + dnsTarget
			}
		}
	}
	config["proxy-groups"] = groups
	config["rules"] = append(rules, "MATCH,DIRECT")
	config["find-process-mode"] = "strict"
	config["tun"] = map[string]any{
		"enable": true, "device": trafficDevice(), "stack": "mixed", "mtu": 1500,
		"auto-route": true, "auto-detect-interface": true, "strict-route": true,
		"dns-hijack":    []string{"any:53", "tcp://any:53"},
		"inet6-address": []string{"fdfe:dcba:9876::1/126"},
	}
	config["dns"] = map[string]any{
		"enable": true, "ipv6": true, "enhanced-mode": "fake-ip", "fake-ip-range": "198.18.0.1/16",
		"fake-ip-range6":          "fdfe:dcba:9876::1/64",
		"default-nameserver":      []string{"1.1.1.1", "9.9.9.9"},
		"nameserver":              []string{"https://1.1.1.1/dns-query", "https://9.9.9.9/dns-query"},
		"proxy-server-nameserver": []string{"https://1.1.1.1/dns-query", "https://9.9.9.9/dns-query"},
		"nameserver-policy":       policy,
	}
	config["sniffer"] = map[string]any{
		"enable": true, "force-dns-mapping": true, "parse-pure-ip": true, "override-destination": false,
		"sniff": map[string]any{"HTTP": map[string]any{"ports": []int{80, 8080}}, "TLS": map[string]any{"ports": []int{443}}, "QUIC": map[string]any{"ports": []int{443}}},
	}
	return nil
}
