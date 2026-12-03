package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"proxyflow/internal/domain"
	"proxyflow/internal/subscriptions"
	"proxyflow/internal/supervisor"
)

func TestCLIProxyLifecycle(t *testing.T) {
	binary, engine := os.Getenv("PROXYFLOW_TEST_CLI"), os.Getenv("PROXYFLOW_TEST_MIHOMO")
	if binary == "" || engine == "" {
		t.Skip("requires PROXYFLOW_TEST_CLI and PROXYFLOW_TEST_MIHOMO")
	}
	a, enabledA := upstream(t, "a")
	b, enabledB := upstream(t, "b")
	c, _ := upstream(t, "c")
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "direct") }))
	defer origin.Close()
	t.Setenv("PROXYFLOW_PROBE_URL", "http://probe.invalid/health")
	dir := t.TempDir()
	run := func(stdin string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append([]string{"--dir", dir, "--mihomo", engine, "--json"}, args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		body, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, body)
		}
		return body
	}
	t.Cleanup(func() { run("", "stop") })
	input := a.URL + "\n" + b.URL + "\n" + c.URL
	nodes, err := subscriptions.Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	run(input, "import")
	allPorts := ports(t, 4)
	httpPort, socksPort, autoPort, balancePort := allPorts[0], allPorts[1], allPorts[2], allPorts[3]
	run("", "proxy", "create", "--name", "http", "--type", "http", "--port", httpPort, "--server", nodes[0].ID)
	run("", "proxy", "create", "--name", "socks", "--type", "socks5", "--port", socksPort, "--server", nodes[2].ID)
	policy := filepath.Join(dir, "policy.json")
	body, _ := json.Marshal(domain.Policy{Mode: "failover", Candidates: []string{nodes[0].ID, nodes[1].ID}})
	if err := os.WriteFile(policy, body, 0600); err != nil {
		t.Fatal(err)
	}
	run("", "proxy", "create", "--name", "auto", "--type", "http", "--port", autoPort, "--policy", policy)
	run("", "proxy", "create", "--name", "balance", "--type", "http", "--port", balancePort, "--mode", "load-balance")
	run("", "start")
	call := func(method, path string, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		response, err := supervisor.Call(context.Background(), dir, method, "/api/"+path, raw)
		if err != nil {
			t.Fatal(method, path, err)
		}
		return response
	}
	call("PUT", "groups", domain.Group{Name: "Резерв"})
	call("PUT", "groups", domain.Group{Name: "Выбранные", Parent: "Резерв", Nodes: []string{nodes[0].ID, nodes[1].ID}})
	call("PUT", "profiles/auto", domain.Profile{Name: "auto", Address: "127.0.0.1", Type: "http", Port: mustPort(t, autoPort), Enabled: true,
		Policy: domain.Policy{Mode: "failover", Candidates: []string{nodes[0].ID, nodes[1].ID}, Groups: []string{"Резерв"}}})

	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	busyProfile := domain.Profile{Name: "busy", Address: "127.0.0.1", Port: busy.Addr().(*net.TCPAddr).Port,
		Type: "http", ServerID: nodes[2].ID, Enabled: true}
	call("POST", "profiles", busyProfile)
	var busyStatus supervisor.Status
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("port status: %+v", busyStatus)
		}
	})
	eventually(t, 12*time.Second, func() bool {
		return json.Unmarshal(call("GET", "status", nil), &busyStatus) == nil && busyStatus.Ports["busy"] != ""
	})
	eventually(t, 8*time.Second, func() bool { return getVia(socksPort, "socks5", origin.URL) == "c" })
	call("DELETE", "profiles/busy", nil)

	t.Log("Windows/Linux/macOS CLI fixture uses real local HTTP and SOCKS5 listeners against three scripted HTTP CONNECT upstreams")
	if got := getVia(httpPort, "http", origin.URL); got != "a" {
		t.Fatalf("HTTP expected a, got %q", got)
	}
	if got := getVia(socksPort, "socks5", origin.URL); got != "c" {
		t.Fatalf("SOCKS5 expected c, got %q", got)
	}
	run("", "proxy", "edit", "--name", "http", "--server", nodes[1].ID)
	eventually(t, 7*time.Second, func() bool { return getVia(httpPort, "http", origin.URL) == "b" })
	authDir := filepath.Join(dir, "auth")
	if err := os.Mkdir(authDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(authDir, "http.json"), []byte(`{"username":"fixture","password":"synthetic"}`), 0600); err != nil {
		t.Fatal(err)
	}
	run("", "proxy", "edit", "--name", "http", "--auth")
	eventually(t, 7*time.Second, func() bool {
		return getVia(httpPort, "http", origin.URL) == "" && getViaAuth(httpPort, "http", origin.URL, url.UserPassword("fixture", "synthetic")) == "b"
	})
	run("", "proxy", "edit", "--name", "http", "--auth=false")
	eventually(t, 7*time.Second, func() bool { return getVia(httpPort, "http", origin.URL) == "b" })
	run("", "servers", "test")
	eventually(t, 15*time.Second, func() bool { return getVia(autoPort, "http", origin.URL) == "a" })
	var sawA, sawB bool
	eventually(t, 7*time.Second, func() bool {
		result := getVia(balancePort, "http", origin.URL)
		sawA = sawA || result == "a"
		sawB = sawB || result == "b"
		return sawA && sawB
	})
	enabledA.Store(false)
	eventually(t, 25*time.Second, func() bool { return getVia(autoPort, "http", origin.URL) == "b" })
	enabledB.Store(false)
	eventually(t, 25*time.Second, func() bool {
		response := run("", "routing", "status")
		var routes map[string]domain.Decision
		if json.Unmarshal(response, &routes) != nil {
			return false
		}
		d, ok := routes["auto"]
		return ok && d.Selected == ""
	})
	if got := getVia(autoPort, "http", origin.URL); got != "" {
		t.Fatalf("blocked route reached a destination: %q", got)
	}
	if got := getVia(socksPort, "socks5", origin.URL); got != "c" {
		t.Fatalf("group failure affected an independent proxy: %q", got)
	}
	enabledA.Store(true)
	enabledB.Store(true)
	run("", "restart")
	if got := getVia(httpPort, "http", origin.URL); got != "b" {
		t.Fatalf("manual choice did not persist: %q", got)
	}

	base, err := supervisor.Dashboard(dir)
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: time.Second}
	response, err := client.Get(base + "api/inventory")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal(response.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"api/inventory", nil)
	req.Header.Set("Origin", "https://example.invalid")
	response, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatal(response.StatusCode)
	}
	raw, _ := json.Marshal(domain.Profile{Name: "public-bind", Address: "0.0.0.0", Port: 1080, Type: "http", ServerID: nodes[0].ID, Enabled: true})
	if _, err := supervisor.Call(context.Background(), dir, "POST", "/api/profiles", raw); err == nil {
		t.Fatal("REST accepted a public listener")
	}
	raw, _ = json.Marshal(domain.Profile{Name: "http", Address: "127.0.0.1", Port: mustPort(t, httpPort), Type: "http", ServerID: nodes[0].ID, Enabled: true})
	if _, err := supervisor.Call(context.Background(), dir, "PUT", "/api/profiles/http", raw); err != nil {
		t.Fatal(err)
	}
	eventually(t, 8*time.Second, func() bool { return getVia(httpPort, "http", origin.URL) == "a" })
	history, err := supervisor.Call(context.Background(), dir, "GET", "/api/history", nil)
	if err != nil || !bytes.Contains(history, []byte(`"ok":true`)) || !bytes.Contains(history, []byte(`"ok":false`)) {
		t.Fatalf("history missing success or failure: %v", err)
	}
}

func mustPort(t *testing.T, value string) int {
	t.Helper()
	port, err := strconv.Atoi(value)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func upstream(t *testing.T, marker string) (*httptest.Server, *atomic.Bool) {
	t.Helper()
	var enabled atomic.Bool
	enabled.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !enabled.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Method != http.MethodConnect {
			fmt.Fprint(w, marker)
			return
		}
		conn, wire, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		fmt.Fprint(wire, "HTTP/1.1 200 Connection Established\r\n\r\n")
		wire.Flush()
		downstream, err := http.ReadRequest(wire.Reader)
		if err != nil {
			return
		}
		downstream.Body.Close()
		fmt.Fprintf(wire, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(marker), marker)
		wire.Flush()
	}))
	t.Cleanup(server.Close)
	return server, &enabled
}

func ports(t *testing.T, count int) []string {
	t.Helper()
	out := make([]string, count)
	for i := range out {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		out[i] = strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	}
	return out
}

func getVia(port, scheme, target string) string {
	return getViaAuth(port, scheme, target, nil)
}

func getViaAuth(port, scheme, target string, user *url.Userinfo) string {
	address := &url.URL{Scheme: scheme, Host: "127.0.0.1:" + port, User: user}
	transport := &http.Transport{Proxy: http.ProxyURL(address), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 1200 * time.Millisecond, Transport: transport}
	response, err := client.Get(target)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(bufio.NewReader(response.Body), 100))
	if err != nil {
		return ""
	}
	return string(b)
}

func eventually(t *testing.T, window time.Duration, check func() bool) {
	t.Helper()
	until := time.Now().Add(window)
	for time.Now().Before(until) {
		if check() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("condition did not become true within", window)
}
