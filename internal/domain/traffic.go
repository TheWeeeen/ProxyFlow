package domain

import (
	"errors"
	"net/netip"
	"strings"
)

type TrafficRule struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	Profile string `json:"profile"`
}

type TrafficConfig struct {
	Enabled bool          `json:"enabled"`
	Rules   []TrafficRule `json:"rules"`
}

// NormalizeTraffic accepts values, never raw engine rules or executable commands.
func NormalizeTraffic(config TrafficConfig) (TrafficConfig, error) {
	if len(config.Rules) > 512 || (config.Enabled && len(config.Rules) == 0) {
		return config, errors.New("для TUN нужно от 1 до 512 правил")
	}
	rules := make([]TrafficRule, 0, len(config.Rules))
	seen := make(map[string]bool)
	for _, r := range config.Rules {
		r.Value, r.Profile = strings.TrimSpace(r.Value), strings.TrimSpace(r.Profile)
		if r.Profile == "" || len(r.Profile) > 192 || strings.ContainsAny(r.Profile, ",\r\n\x00") {
			return config, errors.New("выберите прокси-профиль для каждого правила")
		}
		switch r.Kind {
		case "domain", "domain-suffix":
			r.Value = strings.ToLower(strings.TrimSuffix(r.Value, "."))
			if r.Kind == "domain-suffix" {
				r.Value = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(r.Value, "*."), "+."), ".")
			}
			if !trafficDomain(r.Value) {
				return config, errors.New("укажите домен без URL, порта или пути; для IDN используйте punycode")
			}
		case "ip-cidr":
			if addr, err := netip.ParseAddr(r.Value); err == nil {
				addr = addr.Unmap()
				r.Value = netip.PrefixFrom(addr, addr.BitLen()).String()
			}
			prefix, err := netip.ParsePrefix(r.Value)
			if err != nil {
				return config, errors.New("укажите IP-адрес или подсеть CIDR, например 203.0.113.0/24")
			}
			// Default routes would turn selective routing into a system-wide proxy.
			if prefix.Bits() == 0 {
				return config, errors.New("маршрут /0 не подходит для выборочного режима")
			}
			r.Value = prefix.Masked().String()
		case "process-name":
			if len(r.Value) == 0 || len(r.Value) > 128 || strings.ContainsAny(r.Value, "/\\,:\r\n\x00*?") {
				return config, errors.New("укажите имя приложения, например Discord.exe, без пути и шаблонов")
			}
		default:
			return config, errors.New("неизвестный тип правила трафика")
		}
		key := r.Kind + "\x00" + strings.ToLower(r.Value)
		if seen[key] {
			return config, errors.New("одинаковое правило указано несколько раз")
		}
		seen[key] = true
		rules = append(rules, r)
	}
	config.Rules = rules
	return config, nil
}

func trafficDomain(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// Presets are editable starting points, not a complete list of service endpoints.
func TrafficPresets() map[string][]TrafficRule {
	return map[string][]TrafficRule{
		"YouTube": {
			{Kind: "domain-suffix", Value: "youtube.com"}, {Kind: "domain-suffix", Value: "googlevideo.com"},
			{Kind: "domain-suffix", Value: "ytimg.com"}, {Kind: "domain-suffix", Value: "youtu.be"},
			{Kind: "domain", Value: "youtubei.googleapis.com"}, {Kind: "domain", Value: "youtube.googleapis.com"},
		},
		"Discord": {
			{Kind: "process-name", Value: "Discord.exe"},
			{Kind: "domain-suffix", Value: "discord.com"}, {Kind: "domain-suffix", Value: "discord.gg"},
			{Kind: "domain-suffix", Value: "discordapp.com"}, {Kind: "domain-suffix", Value: "discordapp.net"},
			{Kind: "domain-suffix", Value: "discord.media"},
		},
	}
}
