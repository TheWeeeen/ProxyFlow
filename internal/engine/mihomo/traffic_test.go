package mihomo

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"proxyflow/internal/domain"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTrafficFirstMatchDNSPolicy(t *testing.T) {
	config := map[string]any{"proxy-groups": []map[string]any{}}
	traffic := domain.TrafficConfig{Enabled: true, Rules: []domain.TrafficRule{
		{Kind: "domain-suffix", Value: "service.invalid", Profile: "first"},
		{Kind: "domain", Value: "api.service.invalid", Profile: "second"},
		{Kind: "domain-suffix", Value: "cdn.service.invalid", Profile: "second"},
	}}
	if err := configureTraffic(config, traffic, map[string]string{"first": "a", "second": "b"}); err != nil {
		t.Fatal(err)
	}
	rules := config["rules"].([]string)
	firstTarget := strings.Split(rules[0], ",")[2]
	policy := config["dns"].(map[string]any)["nameserver-policy"].(map[string]any)
	for _, key := range []string{"+.service.invalid", "api.service.invalid", "+.cdn.service.invalid"} {
		if policy[key] != "https://1.1.1.1/dns-query#"+firstTarget {
			t.Fatal("DNS ignored first match", policy)
		}
	}
}

func TestTrafficConfigAndRulesWithoutHostTUN(t *testing.T) {
	inventory := domain.Inventory{Profiles: []domain.Profile{{Name: "test", Address: "127.0.0.1", Port: 1080, Type: "mixed", ServerID: "a", Enabled: true}},
		Servers: []domain.Server{{ID: "a", Config: json.RawMessage(`{"type":"http","server":"127.0.0.1","port":9}`)}},
		Traffic: domain.TrafficConfig{Enabled: true, Rules: []domain.TrafficRule{
			{Kind: "domain-suffix", Value: "only-upstream.invalid", Profile: "test"},
			{Kind: "ip-cidr", Value: "203.0.113.8", Profile: "test"},
			{Kind: "ip-cidr", Value: "2001:db8::8", Profile: "test"},
			{Kind: "process-name", Value: "Discord.exe", Profile: "test"},
		}}}
	body, err := runtimeConfig(inventory, "127.0.0.1:12345", "fixture", "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	rules := raw["rules"].([]any)
	if len(rules) != 5 || rules[4] != "MATCH,DIRECT" || !strings.HasPrefix(rules[2].(string), "IP-CIDR6,") {
		t.Fatal(rules)
	}
	inventory.Traffic.Enabled = false
	disabled, err := runtimeConfig(inventory, "127.0.0.1:12345", "fixture", "", nil, nil)
	if err != nil || strings.Contains(string(disabled), `"tun"`) || !strings.Contains(string(disabled), "MATCH,REJECT") {
		t.Fatal("default mode changed", err)
	}
	if os.Getenv("PROXYFLOW_TEST_MIHOMO") == "" {
		t.Skip("config assertions passed; runtime requires PROXYFLOW_TEST_MIHOMO")
	}
	binary, err := Find(os.Getenv("PROXYFLOW_TEST_MIHOMO"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" {
			w.WriteHeader(400)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(rw, "HTTP/1.1 200 Connection Established\r\n\r\n")
		rw.Flush()
		if _, err := rw.ReadByte(); err == nil {
			rw.WriteByte('P')
			rw.Flush()
		}
	}))
	defer upstream.Close()
	host, port, _ := net.SplitHostPort(upstream.Listener.Addr().String())
	portNumber, _ := strconv.Atoi(port)
	inventory.Servers[0].Config, _ = json.Marshal(map[string]any{"type": "http", "server": host, "port": portNumber})
	inventory.Profiles[0].Port = freePort(t)
	e, err := New(binary, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Apply(ctx, inventory); err != nil {
		t.Fatal(err)
	}
	rulePort := freePort(t)
	for rulePort == inventory.Profiles[0].Port {
		rulePort = freePort(t)
	}
	applyRules := func(enabled bool) {
		t.Helper()
		inventory.Traffic.Enabled = true
		inventory.Profiles[0].Enabled = enabled
		// Validate the real TUN configuration with the pinned engine, but never start
		// that adapter during tests on the developer's host.
		checked, err := e.prepare(ctx, inventory)
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(checked)
		data, err := os.ReadFile(checked)
		if err != nil {
			t.Fatal(err)
		}
		var config map[string]any
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		config["tun"] = map[string]any{"enable": false}
		config["listeners"] = append(config["listeners"].([]any), map[string]any{"name": "rules-fixture", "type": "http", "listen": "127.0.0.1", "port": rulePort})
		data, _ = json.Marshal(config)
		path := filepath.Join(e.dir, "rules-fixture.json")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := e.reload(ctx, path); err != nil {
			t.Fatal(err)
		}
		if err := e.waitReady(ctx, inventory.Profiles, false); err != nil {
			t.Fatal(err)
		}
	}
	exchange := func(destination string) (byte, error) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", rulePort), time.Second)
		if err != nil {
			return 0, err
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", destination, destination)
		reader := bufio.NewReader(conn)
		res, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
		if err != nil {
			return 0, err
		}
		if res.StatusCode != 200 {
			return 0, fmt.Errorf("CONNECT %d", res.StatusCode)
		}
		conn.Write([]byte{1})
		return reader.ReadByte()
	}
	applyRules(true)
	for _, destination := range []string{"only-upstream.invalid:443", "203.0.113.8:443", "[2001:db8::8]:443"} {
		if marker, err := exchange(destination); err != nil || marker != 'P' {
			t.Fatalf("selected %s: %q %v", destination, marker, err)
		}
	}
	checkHTTP(t, inventory.Profiles[0].Port, 'P')
	origin, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer origin.Close()
	go func() {
		conn, err := origin.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		var b [1]byte
		if _, err := conn.Read(b[:]); err == nil {
			conn.Write([]byte{'D'})
		}
	}()
	if marker, err := exchange(origin.Addr().String()); err != nil || marker != 'D' {
		t.Fatalf("unmatched DIRECT: %q %v", marker, err)
	}
	applyRules(false)
	if marker, err := exchange("203.0.113.8:443"); err == nil {
		t.Fatalf("disabled profile forwarded traffic %q", marker)
	}
}
