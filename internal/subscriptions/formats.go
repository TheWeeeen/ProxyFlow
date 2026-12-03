package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// Convert native profiles into the same restricted node representation as URI/YAML.
// No imported command, route, DNS setting or external file is applied to the host.
func nativeProfile(data []byte) ([]byte, bool, error) {
	text := string(data)
	lower := strings.ToLower(text)
	for _, line := range strings.Split(lower, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, ";") {
			lower = line
			break
		}
	}
	var nodes []map[string]any
	var err error
	switch {
	case strings.HasPrefix(strings.TrimSpace(lower), "[interface]"):
		nodes, err = wireguardProfile(text)
	case strings.HasPrefix(strings.TrimSpace(text), "{"):
		var document map[string]json.RawMessage
		if json.Unmarshal(data, &document) != nil || document["outbounds"] == nil {
			return nil, false, nil
		}
		var outbounds []map[string]any
		if json.Unmarshal(document["outbounds"], &outbounds) != nil {
			return nil, true, errFormat
		}
		for _, out := range outbounds {
			node, convertErr := singOutbound(out)
			if convertErr != nil {
				node = map[string]any{"type": "unsupported-sing-box"}
			}
			nodes = append(nodes, node)
		}
	default:
		recognized := false
		for _, line := range strings.Split(strings.ToLower(text), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 && fields[0] == "remote" {
				recognized = true
				break
			}
		}
		if !recognized {
			return nil, false, nil
		}
		nodes, err = openVPNProfile(text)
	}
	if err != nil {
		return nil, true, err
	}
	encoded, err := json.Marshal(nodes)
	return encoded, true, err
}

func stringValue(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func values(s string) []string {
	out := []string{}
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
func validWGKey(s string) bool {
	b, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(b) == 32
}

func wireguardProfile(text string) ([]map[string]any, error) {
	iface := map[string]string{}
	peers := []map[string]string{}
	var current map[string]string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		switch strings.ToLower(line) {
		case "":
			continue
		case "[interface]":
			current = iface
			continue
		case "[peer]":
			current = map[string]string{}
			peers = append(peers, current)
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || current == nil {
			return nil, errFormat
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if (k == "address" || k == "dns" || k == "allowedips") && current[k] != "" {
			v = current[k] + "," + v
		}
		current[k] = v
	}
	if len(peers) != 1 {
		return nil, errors.New("WireGuard .conf требует ровно один Peer; сложные профили добавьте в Mihomo YAML")
	}
	for k := range iface {
		switch k {
		case "address", "privatekey", "dns", "mtu", "listenport", "table", "preup", "postup", "predown", "postdown", "saveconfig", "fwmark":
		default:
			return nil, errors.New("неподдерживаемые параметры WireGuard; AmneziaWG требует отдельной записи Mihomo")
		}
	}
	peer := peers[0]
	for k := range peer {
		switch k {
		case "endpoint", "publickey", "presharedkey", "allowedips", "persistentkeepalive":
		default:
			return nil, errFormat
		}
	}
	if !validWGKey(iface["privatekey"]) || !validWGKey(peer["publickey"]) {
		return nil, errors.New("ключ WireGuard должен содержать 32 байта в Base64")
	}
	host, port, err := net.SplitHostPort(peer["endpoint"])
	if err != nil {
		return nil, errors.New("WireGuard требует Endpoint в формате адрес:порт")
	}
	n := map[string]any{"type": "wireguard", "server": host, "port": port, "private-key": iface["privatekey"], "public-key": peer["publickey"], "udp": true}
	for _, v := range values(iface["address"]) {
		prefix, err := netip.ParsePrefix(v)
		if err != nil {
			return nil, errFormat
		}
		field := "ip"
		if prefix.Addr().Is6() {
			field = "ipv6"
		}
		if n[field] != nil {
			return nil, errors.New("WireGuard поддерживает один адрес каждого семейства")
		}
		n[field] = prefix.Addr().String()
	}
	if n["ip"] == nil && n["ipv6"] == nil {
		return nil, errors.New("WireGuard требует Address")
	}
	allowed := values(peer["allowedips"])
	if len(allowed) == 0 {
		return nil, errors.New("WireGuard требует AllowedIPs")
	}
	for i, v := range allowed {
		prefix, err := netip.ParsePrefix(v)
		if err != nil {
			return nil, errFormat
		}
		allowed[i] = prefix.Masked().String()
	}
	n["allowed-ips"] = allowed
	if dns := values(iface["dns"]); len(dns) > 0 {
		n["dns"] = dns
	}
	if key := peer["presharedkey"]; key != "" {
		if !validWGKey(key) {
			return nil, errFormat
		}
		n["pre-shared-key"] = key
	}
	for source, target := range map[string]string{"mtu": "mtu", "persistentkeepalive": "persistent-keepalive"} {
		value := iface[source]
		if source == "persistentkeepalive" {
			value = peer[source]
		}
		if value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 0 {
				return nil, errFormat
			}
			n[target] = parsed
		}
	}
	return []map[string]any{n}, nil
}

func singOutbound(out map[string]any) (map[string]any, error) {
	kind := stringValue(out, "type")
	switch kind {
	case "shadowsocks":
		kind = "ss"
	case "socks":
		kind = "socks5"
	}
	fields := map[string]map[string]string{
		"vless":  {"uuid": "uuid", "flow": "flow", "packet_encoding": "packet-encoding"},
		"vmess":  {"uuid": "uuid", "security": "cipher", "alter_id": "alterId", "packet_encoding": "packet-encoding"},
		"trojan": {"password": "password"}, "anytls": {"password": "password"},
		"ss":   {"method": "cipher", "password": "password"},
		"http": {"username": "username", "password": "password"}, "socks5": {"username": "username", "password": "password"},
		"hysteria2": {"password": "password", "up_mbps": "up", "down_mbps": "down"},
		"tuic":      {"uuid": "uuid", "password": "password", "congestion_control": "congestion-controller", "udp_relay_mode": "udp-relay-mode"},
	}
	mapping, ok := fields[kind]
	if !ok {
		return nil, errFormat
	}
	for k := range out {
		if _, ok := mapping[k]; ok {
			continue
		}
		switch k {
		case "type", "tag", "server", "server_port", "tls", "transport", "network", "version":
		default:
			return nil, errFormat
		}
	}
	if kind == "socks5" && out["version"] != nil && out["version"] != "5" && out["version"] != float64(5) {
		return nil, errFormat
	}
	n := map[string]any{"type": kind, "server": out["server"], "port": out["server_port"], "udp": out["network"] != "tcp"}
	for original, target := range mapping {
		if v, ok := out[original]; ok {
			n[target] = v
		}
	}
	if kind == "vmess" {
		if n["cipher"] == nil {
			n["cipher"] = "auto"
		}
		if n["alterId"] == nil {
			n["alterId"] = 0
		}
	}
	tls, _ := out["tls"].(map[string]any)
	if out["tls"] != nil && tls == nil {
		return nil, errFormat
	}
	if tls["enabled"] != nil {
		if _, ok := tls["enabled"].(bool); !ok {
			return nil, errFormat
		}
	}
	enabled := tls["enabled"] == true
	if (kind == "trojan" || kind == "anytls" || kind == "hysteria2" || kind == "tuic") && !enabled {
		return nil, errFormat
	}
	if enabled {
		if kind == "ss" {
			return nil, errFormat
		}
		for k := range tls {
			switch k {
			case "enabled", "server_name", "insecure", "alpn", "utls", "reality":
			default:
				return nil, errFormat
			}
		}
		// Reject disabled certificate verification instead of silently weakening TLS.
		if tls["insecure"] == true {
			return nil, errors.New("проверка TLS должна быть включена")
		}
		if kind == "vless" || kind == "vmess" || kind == "http" || kind == "socks5" {
			n["tls"] = true
		}
		field := "sni"
		if kind == "vless" || kind == "vmess" {
			field = "servername"
		}
		n[field] = out["server"]
		if host := stringValue(tls, "server_name"); host != "" {
			n[field] = host
		}
		if tls["alpn"] != nil {
			n["alpn"] = tls["alpn"]
		}
		if u, ok := tls["utls"].(map[string]any); ok && u["enabled"] == true {
			n["client-fingerprint"] = u["fingerprint"]
			if n["client-fingerprint"] == nil {
				n["client-fingerprint"] = "chrome"
			}
		}
		if r, ok := tls["reality"].(map[string]any); ok && r["enabled"] == true {
			n["reality-opts"] = map[string]any{"public-key": r["public_key"], "short-id": r["short_id"]}
			if r["short_id"] == nil {
				n["reality-opts"].(map[string]any)["short-id"] = ""
			}
		}
	}
	t, isTransport := out["transport"].(map[string]any)
	if out["transport"] != nil && !isTransport {
		return nil, errFormat
	}
	if isTransport {
		if kind != "vless" && kind != "vmess" && kind != "trojan" {
			return nil, errFormat
		}
		mode := stringValue(t, "type")
		allowed := map[string]string{"path": "path", "headers": "headers", "max_early_data": "max-early-data", "early_data_header_name": "early-data-header-name"}
		if mode == "grpc" {
			allowed = map[string]string{"service_name": "grpc-service-name"}
		} else if mode != "ws" {
			return nil, errFormat
		}
		opts := map[string]any{}
		for k, v := range t {
			if k == "type" {
				continue
			}
			target, ok := allowed[k]
			if !ok {
				return nil, errFormat
			}
			opts[target] = v
		}
		n["network"], n[mode+"-opts"] = mode, opts
	}
	return n, nil
}

func openVPNProfile(text string) ([]map[string]any, error) {
	options := map[string][][]string{}
	blocks := map[string]string{}
	current := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if current != "" {
			if strings.ToLower(line) == "</"+current+">" {
				blocks[current] = strings.TrimSpace(blocks[current])
				current = ""
			} else {
				blocks[current] += raw + "\n"
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "<") && strings.HasSuffix(line, ">") {
			current = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(line, "<"), ">"))
			switch current {
			case "ca", "cert", "key", "tls-auth", "tls-crypt", "tls-crypt-v2", "auth-user-pass":
			default:
				return nil, errors.New("неподдерживаемый блок OpenVPN")
			}
			if _, exists := blocks[current]; exists {
				return nil, errFormat
			}
			blocks[current] = ""
			continue
		}
		// Paths, executable hooks and advanced TLS policy cannot be safely translated.
		args := strings.Fields(strings.SplitN(strings.SplitN(line, "#", 2)[0], ";", 2)[0])
		if len(args) == 0 {
			continue
		}
		k := strings.ToLower(args[0])
		args = args[1:]
		switch k {
		case "remote", "port", "proto", "dev", "auth", "cipher", "data-ciphers", "data-ciphers-fallback", "key-direction", "comp-lzo", "ping", "ping-restart", "tran-window", "tun-mtu", "auth-user-pass", "remote-cert-tls", "ca", "cert", "key", "tls-auth", "tls-crypt", "tls-crypt-v2":
		case "client", "tls-client", "nobind", "persist-key", "persist-tun", "resolv-retry", "verb", "mute", "remote-random", "route", "route-ipv6", "redirect-gateway", "dhcp-option", "pull", "explicit-exit-notify", "sndbuf", "rcvbuf", "auth-nocache":
			continue
		default:
			return nil, errors.New("неподдерживаемая директива OpenVPN; используйте совместимый inline-профиль")
		}
		options[k] = append(options[k], args)
	}
	if current != "" || len(options["remote"]) == 0 || !strings.Contains(blocks["ca"], "-----BEGIN CERTIFICATE-----") {
		return nil, errors.New("OpenVPN требует remote и закрытый встроенный блок CA")
	}
	first := func(k, fallback string) string {
		if rows := options[k]; len(rows) > 0 && len(rows[0]) > 0 {
			return strings.Trim(rows[0][0], "\"'")
		}
		return fallback
	}
	if first("dev", "tun") != "tun" || first("remote-cert-tls", "server") != "server" {
		return nil, errors.New("поддерживается OpenVPN dev tun с проверкой серверного сертификата")
	}
	common := map[string]any{"type": "openvpn", "udp": true, "dev": "tun"}
	for _, k := range []string{"ca", "cert", "key", "tls-auth", "tls-crypt", "tls-crypt-v2"} {
		if len(options[k]) > 0 && blocks[k] == "" {
			return nil, errors.New("сертификаты и ключи OpenVPN должны быть встроены")
		}
		if blocks[k] != "" {
			common[k] = blocks[k]
		}
	}
	if credentials := strings.Split(blocks["auth-user-pass"], "\n"); len(credentials) == 2 {
		common["username"], common["password"] = strings.TrimSpace(credentials[0]), strings.TrimSpace(credentials[1])
	}
	if len(options["auth-user-pass"]) > 0 && (common["username"] == nil || common["password"] == nil) {
		return nil, errors.New("OpenVPN требует встроенный блок auth-user-pass с логином и паролем")
	}
	for _, k := range []string{"auth", "cipher", "data-ciphers-fallback", "key-direction", "comp-lzo"} {
		if v := first(k, ""); v != "" {
			common[k] = v
		}
	}
	if v := first("data-ciphers", ""); v != "" {
		common["data-ciphers"] = strings.Split(v, ":")
	}
	if rows := options["tls-auth"]; len(rows) > 0 && len(rows[0]) > 1 {
		common["key-direction"] = rows[0][1]
	}
	for source, target := range map[string]string{"ping": "ping", "ping-restart": "ping-restart", "tran-window": "tran-window", "tun-mtu": "mtu"} {
		if value := first(source, ""); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 0 {
				return nil, errFormat
			}
			common[target] = parsed
		}
	}
	nodes := []map[string]any{}
	for _, args := range options["remote"] {
		if len(args) < 1 || len(args) > 3 {
			return nil, errFormat
		}
		n := map[string]any{}
		for k, v := range common {
			n[k] = v
		}
		n["server"], n["port"] = strings.Trim(args[0], "\"'"), first("port", "1194")
		if len(args) > 1 {
			n["port"] = args[1]
		}
		proto := first("proto", "udp")
		if len(args) > 2 {
			proto = args[2]
		}
		switch proto {
		case "udp", "udp4", "udp6":
			n["proto"] = "udp"
		case "tcp", "tcp-client", "tcp4-client", "tcp6-client":
			n["proto"] = "tcp"
		default:
			return nil, errFormat
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}
