package subscriptions

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
	"proxyflow/internal/domain"
)

const MaxSize = 4 << 20

var (
	errFormat      = errors.New("неподдерживаемый или некорректный формат импорта")
	uuid           = regexp.MustCompile("(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
	protocolFields = map[string]string{
		"http":      "username password tls sni",
		"socks5":    "username password tls udp sni",
		"ss":        "cipher password udp",
		"trojan":    "password sni alpn udp network ws-opts grpc-opts",
		"vless":     "uuid tls servername flow encryption packet-encoding network client-fingerprint reality-opts ws-opts grpc-opts xhttp-opts udp alpn",
		"vmess":     "uuid alterId cipher tls servername network ws-opts grpc-opts udp",
		"hysteria2": "password sni obfs obfs-password alpn ports up down",
		"tuic":      "uuid password token sni alpn congestion-controller udp-relay-mode reduce-rtt",
		"wireguard": "ip ipv6 private-key public-key pre-shared-key reserved allowed-ips mtu udp persistent-keepalive dns",
		"anytls":    "password sni alpn client-fingerprint udp",
		"openvpn":   "proto username password ca cert key tls-auth key-direction tls-crypt tls-crypt-v2 auth cipher data-ciphers data-ciphers-fallback comp-lzo ping ping-restart tran-window mtu dev udp dns remote-dns-resolve",
	}
)

func Read(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil || len(b) > MaxSize {
		return nil, errors.New("ошибка чтения или размер превышает 4 МиБ")
	}
	return b, nil
}

func Parse(data []byte) ([]domain.Server, error) {
	return parse(bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})), true, nil)
}

type ParseReport struct {
	Rejected   int `json:"rejected"`
	Duplicates int `json:"duplicates"`
}

func ParsePartial(data []byte) ([]domain.Server, ParseReport, error) {
	var report ParseReport
	nodes, err := parse(bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})), true, &report)
	return nodes, report, err
}

func parse(data []byte, decode bool, report *ParseReport) ([]domain.Server, error) {
	if len(data) == 0 || len(data) > MaxSize {
		return nil, errFormat
	}
	var nodes []map[string]any
	if converted, recognized, err := nativeProfile(data); recognized {
		if err != nil {
			return nil, err
		}
		return parse(converted, false, report)
	}
	if bytes.HasPrefix(data, []byte("[")) {
		if json.Unmarshal(data, &nodes) != nil {
			return nil, errFormat
		}
	} else if bytes.HasPrefix(data, []byte("{")) {
		var document struct{ Proxies []map[string]any }
		if json.Unmarshal(data, &document) != nil {
			return nil, errFormat
		}
		nodes = document.Proxies
	} else if startsWithURI(data) {
		for lineNo, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			node, err := parseURI(line)
			if err != nil {
				if report == nil {
					return nil, fmt.Errorf("строка %d: %w", lineNo+1, err)
				}
				report.Rejected++
				continue
			}
			nodes = append(nodes, node)
		}
	} else {
		var document struct {
			Proxies []map[string]any `yaml:"proxies"`
		}
		d := yaml.NewDecoder(bytes.NewReader(data))
		if d.Decode(&document) == nil && len(document.Proxies) > 0 {
			var extra any
			if d.Decode(&extra) != io.EOF {
				return nil, errFormat
			}
			nodes = document.Proxies
		} else if decode {
			decoded, err := decode64(strings.Join(strings.Fields(string(data)), ""))
			if err == nil {
				return parse(bytes.TrimSpace(decoded), false, report)
			}
		}
	}
	if len(nodes) == 0 || len(nodes) > 10000 {
		return nil, errFormat
	}
	result := make([]domain.Server, 0, len(nodes))
	seen := make(map[string]bool)
	for i, node := range nodes {
		server, err := normalize(node)
		if err != nil {
			if report == nil {
				return nil, fmt.Errorf("узел %d: %w", i+1, err)
			}
			report.Rejected++
			continue
		}
		if !seen[server.ID] {
			seen[server.ID] = true
			result = append(result, server)
		} else if report != nil {
			report.Duplicates++
		}
	}
	if len(result) == 0 {
		return nil, errFormat
	}
	return result, nil
}

func startsWithURI(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		prefix, _, ok := strings.Cut(line, "://")
		return ok && !strings.ContainsAny(prefix, " \t")
	}
	return false
}

func normalize(node map[string]any) (domain.Server, error) {
	kind, _ := node["type"].(string)
	fields, ok := protocolFields[kind]
	if !ok {
		return domain.Server{}, errors.New("неподдерживаемый протокол")
	}
	rawHost, _ := node["server"].(string)
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rawHost), "."))
	port, err := strconv.Atoi(fmt.Sprint(node["port"]))
	if err != nil || port < 1 || port > 65535 || !validHost(host) {
		return domain.Server{}, errors.New("некорректный адрес или порт")
	}
	config := map[string]any{"type": kind, "server": host, "port": port}
	for _, field := range strings.Fields(fields) {
		if value, ok := node[field]; ok {
			config[field] = value
		}
	}
	if fingerprint, found := node["fingerprint"]; found {
		pin, ok := fingerprint.(string)
		pin = strings.ToLower(strings.ReplaceAll(pin, ":", ""))
		decoded, err := hex.DecodeString(pin)
		if !ok || err != nil || len(decoded) != sha256.Size {
			return domain.Server{}, errors.New("отпечаток сертификата должен быть SHA-256")
		}
		config["fingerprint"] = pin
	}
	if value, ok := config["uuid"].(string); ok {
		config["uuid"] = strings.ToLower(value)
	}
	if kind == "vless" || kind == "vmess" || (kind == "tuic" && config["token"] == nil) {
		if value, _ := config["uuid"].(string); !uuid.MatchString(value) {
			return domain.Server{}, errors.New("некорректный UUID")
		}
	}
	required := map[string]string{"ss": "cipher password", "trojan": "password", "anytls": "password", "openvpn": "ca", "hysteria2": "password", "wireguard": "private-key public-key"}
	for _, field := range strings.Fields(required[kind]) {
		if value, _ := config[field].(string); value == "" {
			return domain.Server{}, errors.New("отсутствует обязательный параметр " + field)
		}
	}
	if kind == "wireguard" || kind == "openvpn" {
		config["remote-dns-resolve"] = true
		config["udp"] = true
		if value := config["dns"]; value == nil {
			config["dns"] = []string{"1.1.1.1"}
		} else {
			list, ok := value.([]any)
			if !ok || len(list) == 0 {
				return domain.Server{}, errors.New("DNS WireGuard должен содержать IP-адреса")
			}
			for _, entry := range list {
				address, _ := entry.(string)
				if net.ParseIP(address) == nil {
					return domain.Server{}, errors.New("DNS WireGuard должен содержать IP-адреса")
				}
			}
		}
	}
	for _, field := range []string{"ca", "cert", "key"} {
		if value, ok := config[field].(string); ok && !strings.Contains(value, "-----BEGIN ") {
			return domain.Server{}, errors.New("сертификаты и ключи должны быть встроены в профиль")
		}
	}
	// Ignore the subscription's display label. It can contain private URLs or credentials.
	data, err := json.Marshal(config)
	if err != nil {
		return domain.Server{}, errFormat
	}
	id := fmt.Sprintf("%x", sha256.Sum256(data))
	return domain.Server{ID: id, Name: kind + "-" + id[:12], Type: kind, Config: data}, nil
}

func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func parseURI(raw string) (map[string]any, error) {
	if rest, ok := strings.CutPrefix(raw, "vmess://"); ok {
		data, err := decode64(strings.SplitN(rest, "#", 2)[0])
		var item map[string]any
		if err != nil || json.Unmarshal(data, &item) != nil {
			return nil, errFormat
		}
		node := map[string]any{"type": "vmess", "server": item["add"], "port": item["port"], "uuid": item["id"], "cipher": "auto", "alterId": 0}
		if aid := item["aid"]; aid != nil {
			n, err := strconv.Atoi(fmt.Sprint(aid))
			if err != nil || n < 0 {
				return nil, errFormat
			}
			node["alterId"] = n
		}
		if item["tls"] == "tls" {
			node["tls"] = true
		}
		if sni, _ := item["sni"].(string); sni != "" {
			node["servername"] = sni
		}
		network, _ := item["net"].(string)
		path, _ := item["path"].(string)
		host, _ := item["host"].(string)
		return node, transport(node, network, path, host, "")
	}
	if rest, ok := strings.CutPrefix(raw, "ss://"); ok {
		return shadowsocks(rest)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Port() == "" {
		return nil, errFormat
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errFormat
	}
	node := map[string]any{"type": u.Scheme, "server": u.Hostname(), "port": u.Port()}
	user, password := "", ""
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}
	switch u.Scheme {
	case "http", "https", "socks5":
		if u.Scheme == "https" {
			node["type"] = "http"
			node["tls"] = true
		}
		if user != "" {
			node["username"] = user
			node["password"] = password
		}
	case "vless", "trojan":
		if u.Scheme == "vless" {
			node["uuid"] = user
		} else {
			node["password"] = user
		}
		nameKey := "servername"
		if u.Scheme == "trojan" {
			nameKey = "sni"
		}
		if sni := q.Get("sni"); sni != "" {
			node[nameKey] = sni
		}
		switch q.Get("security") {
		case "", "none":
		case "tls":
			node["tls"] = true
		case "reality":
			if u.Scheme != "vless" || q.Get("pbk") == "" {
				return nil, errFormat
			}
			node["tls"] = true
			node["reality-opts"] = map[string]any{"public-key": q.Get("pbk"), "short-id": q.Get("sid")}
		default:
			return nil, errFormat
		}
		if flow := q.Get("flow"); flow != "" {
			node["flow"] = flow
		}
		if fp := q.Get("fp"); fp != "" {
			node["client-fingerprint"] = fp
		}
		if err := transport(node, q.Get("type"), q.Get("path"), q.Get("host"), q.Get("serviceName")); err != nil {
			return nil, err
		}
	case "hysteria2", "hy2":
		node["type"] = "hysteria2"
		node["password"] = user
		if password != "" {
			node["password"] = user + ":" + password
		}
		for _, key := range []string{"sni", "obfs", "obfs-password"} {
			if value := q.Get(key); value != "" {
				node[key] = value
			}
		}
	case "anytls":
		node["password"] = user
		if password != "" {
			node["password"] = user + ":" + password
		}
		if sni := q.Get("sni"); sni != "" {
			node["sni"] = sni
		}
	case "tuic":
		node["uuid"] = user
		node["password"] = password
		for _, key := range []string{"sni", "congestion-controller", "udp-relay-mode"} {
			if value := q.Get(key); value != "" {
				node[key] = value
			}
		}
	default:
		return nil, errFormat
	}
	if opts, ok := node["xhttp-opts"].(map[string]any); ok {
		if mode := q.Get("mode"); mode != "" {
			opts["mode"] = mode
		}
		if q.Get("extra") != "" {
			return nil, errors.New("параметры XHTTP extra добавьте готовой записью Mihomo YAML")
		}
	}
	if alpn := q.Get("alpn"); alpn != "" {
		node["alpn"] = strings.Split(alpn, ",")
	}
	return node, nil
}

func transport(node map[string]any, network, path, host, service string) error {
	switch network {
	case "", "tcp", "raw":
	case "ws":
		node["network"] = "ws"
		opts := map[string]any{"path": path}
		if host != "" {
			opts["headers"] = map[string]string{"Host": host}
		}
		node["ws-opts"] = opts
	case "xhttp":
		node["network"] = "xhttp"
		opts := map[string]any{"path": path}
		if host != "" {
			opts["host"] = host
		}
		node["xhttp-opts"] = opts
	case "grpc":
		node["network"] = "grpc"
		if service == "" {
			service = path
		}
		node["grpc-opts"] = map[string]any{"grpc-service-name": service}
	default:
		return errors.New("неподдерживаемый транспорт")
	}
	return nil
}

func shadowsocks(rest string) (map[string]any, error) {
	body := strings.SplitN(rest, "#", 2)[0]
	if _, query, ok := strings.Cut(body, "?"); ok && query != "" {
		return nil, errors.New("плагины Shadowsocks пока не поддерживаются")
	}
	body = strings.SplitN(body, "?", 2)[0]
	if !strings.Contains(body, "@") {
		data, err := decode64(body)
		if err != nil {
			return nil, errFormat
		}
		body = string(data)
	}
	at := strings.LastIndexByte(body, '@')
	if at < 0 {
		return nil, errFormat
	}
	credentials, err := url.PathUnescape(body[:at])
	if err != nil {
		return nil, errFormat
	}
	if !strings.Contains(credentials, ":") {
		b, err := decode64(credentials)
		if err != nil {
			return nil, errFormat
		}
		credentials = string(b)
	}
	cipher, password, ok := strings.Cut(credentials, ":")
	host, port, err := net.SplitHostPort(strings.TrimSuffix(body[at+1:], "/"))
	if !ok || err != nil {
		return nil, errFormat
	}
	return map[string]any{"type": "ss", "server": host, "port": port, "cipher": cipher, "password": password}, nil
}

func decode64(value string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(value); err == nil {
			return b, nil
		}
	}
	return nil, errFormat
}
