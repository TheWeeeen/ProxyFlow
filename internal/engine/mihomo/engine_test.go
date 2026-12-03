package mihomo

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"proxyflow/internal/domain"
)

func TestLocalListeners(t *testing.T) {
	binary, err := Find(os.Getenv("PROXYFLOW_TEST_MIHOMO"))
	if os.Getenv("PROXYFLOW_TEST_MIHOMO") == "" {
		t.Skip("requires PROXYFLOW_TEST_MIHOMO")
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	makeUpstream := func(marker string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "CONNECT" || r.Host != "only-upstream.invalid:443" {
				t.Errorf("unexpected upstream request %s %s", r.Method, r.Host)
				w.WriteHeader(400)
				return
			}
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			fmt.Fprint(rw, "HTTP/1.1 200 Connection Established\r\n\r\n")
			rw.Flush()
			conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, err := rw.ReadByte(); err != nil {
				return
			}
			fmt.Fprint(rw, marker)
			rw.Flush()
		}))
		t.Cleanup(s.Close)
		return s
	}
	a, b := makeUpstream("A"), makeUpstream("B")
	node := func(id, address string) domain.Server {
		host, rawPort, _ := net.SplitHostPort(address)
		port, _ := strconv.Atoi(rawPort)
		data, _ := json.Marshal(map[string]any{"type": "http", "server": host, "port": port})
		return domain.Server{ID: id, Type: "http", Config: data}
	}
	httpPort, socksPort := freePort(t), freePort(t)
	for httpPort == socksPort {
		socksPort = freePort(t)
	}
	inventory := domain.Inventory{
		Servers: []domain.Server{node("a", a.Listener.Addr().String()), node("b", b.Listener.Addr().String())},
		Profiles: []domain.Profile{
			{Name: "http", Type: "http", Address: "127.0.0.1", Port: httpPort, ServerID: "a", Enabled: true},
			{Name: "socks", Type: "socks5", Address: "127.0.0.1", Port: socksPort, ServerID: "b", Enabled: true},
		},
	}
	e, err := New(binary, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err = e.Apply(ctx, inventory); err != nil {
		t.Fatal(err)
	}
	checkHTTP(t, httpPort, 'A')
	checkSOCKS(t, socksPort, 'B')
	inventory.Profiles = append([]domain.Profile(nil), inventory.Profiles...)
	inventory.Profiles[0].ServerID = "b"
	if err = e.Apply(ctx, inventory); err != nil {
		t.Fatal(err)
	}
	checkHTTP(t, httpPort, 'B')
	checkSOCKS(t, socksPort, 'B')
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	bad := domain.Inventory{Servers: inventory.Servers, Profiles: append([]domain.Profile(nil), inventory.Profiles...)}
	bad.Profiles[0].Port = busy.Addr().(*net.TCPAddr).Port
	if err := e.Apply(ctx, bad); err == nil {
		t.Fatal("applied a configuration with a port in use")
	}
	checkHTTP(t, httpPort, 'B')
	if err := e.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.done:
	case <-ctx.Done():
		t.Fatal("Mihomo process did not exit")
	}
	if err := e.Apply(ctx, inventory); err != nil {
		t.Fatal(err)
	}
	checkHTTP(t, httpPort, 'B')
	checkSOCKS(t, socksPort, 'B')
	// A failed upstream must not cause even a loopback CONNECT to reach the origin.
	b.Close()
	origin, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer origin.Close()
	conn := connect(t, httpPort)
	defer conn.Close()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", origin.Addr(), origin.Addr())
	reader := bufio.NewReader(conn)
	res, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
	if err == nil {
		defer res.Body.Close()
		if res.StatusCode == 200 {
			conn.Write([]byte{1})
			if _, err := reader.ReadByte(); err == nil {
				t.Fatal("unexpected data through a dead outbound")
			}
		}
	}
	origin.(*net.TCPListener).SetDeadline(time.Now().Add(200 * time.Millisecond))
	if direct, err := origin.Accept(); err == nil {
		direct.Close()
		t.Fatal("direct connection reached origin")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func connect(t *testing.T, port int) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

func checkHTTP(t *testing.T, port int, want byte) {
	t.Helper()
	conn := connect(t, port)
	defer conn.Close()
	fmt.Fprint(conn, "CONNECT only-upstream.invalid:443 HTTP/1.1\r\nHost: only-upstream.invalid:443\r\n\r\n")
	reader := bufio.NewReader(conn)
	res, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", res, err)
	}
	conn.Write([]byte{1})
	got, err := reader.ReadByte()
	if err != nil || got != want {
		t.Fatalf("HTTP upstream marker: %q %v", got, err)
	}
}

func checkSOCKS(t *testing.T, port int, want byte) {
	t.Helper()
	conn := connect(t, port)
	defer conn.Close()
	conn.Write([]byte{5, 1, 0})
	reply := make([]byte, 2)
	if _, err := io.ReadFull(conn, reply); err != nil || reply[0] != 5 || reply[1] != 0 {
		t.Fatalf("SOCKS negotiation: %v %v", reply, err)
	}
	host := "only-upstream.invalid"
	req := append([]byte{5, 1, 0, 3, byte(len(host))}, host...)
	conn.Write(append(req, 1, 187))
	reader := bufio.NewReader(conn)
	header := make([]byte, 4)
	if _, err := io.ReadFull(reader, header); err != nil || header[0] != 5 || header[1] != 0 {
		t.Fatalf("SOCKS CONNECT: %v %v", header, err)
	}
	size := 4
	switch header[3] {
	case 4:
		size = 16
	case 3:
		n, err := reader.ReadByte()
		if err != nil {
			t.Fatal(err)
		}
		size = int(n)
	}
	if _, err := io.CopyN(io.Discard, reader, int64(size+2)); err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte{1})
	got, err := reader.ReadByte()
	if err != nil || got != want {
		t.Fatalf("SOCKS upstream marker: %q %v", got, err)
	}
}
