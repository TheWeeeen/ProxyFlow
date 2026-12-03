package fixture

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

func TestWireGuardThroughCLI(t *testing.T) {
	cli, engine := os.Getenv("PROXYFLOW_TEST_CLI"), os.Getenv("PROXYFLOW_TEST_MIHOMO")
	if cli == "" || engine == "" {
		t.Skip("requires PROXYFLOW_TEST_CLI and PROXYFLOW_TEST_MIHOMO")
	}

	serverKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	virtualServer := netip.MustParseAddr("10.91.0.1")
	virtualClient := netip.MustParseAddr("10.91.0.2")
	tunnel, stack, err := netstack.CreateNetTUN([]netip.Addr{virtualServer}, nil, 1420)
	if err != nil {
		t.Fatal(err)
	}
	peer := device.NewDevice(tunnel, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	defer peer.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := udp.LocalAddr().(*net.UDPAddr).Port
	udp.Close()
	setup := fmt.Sprintf("private_key=%x\nlisten_port=%d\npublic_key=%x\nallowed_ip=%s/32\n", serverKey.Bytes(), port, clientKey.PublicKey().Bytes(), virtualClient)
	if peer.IpcSet(setup) != nil || peer.Up() != nil {
		t.Fatal("wireguard fixture setup failed")
	}
	service, err := stack.ListenTCP(&net.TCPAddr{IP: net.IP(virtualServer.AsSlice()), Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "wireguard-fixture") }), ReadHeaderTimeout: time.Second}
	defer httpServer.Close()
	go httpServer.Serve(service)
	dnsConn, err := stack.ListenUDP(&net.UDPAddr{IP: net.IP(virtualServer.AsSlice()), Port: 53})
	if err != nil {
		t.Fatal(err)
	}
	defer dnsConn.Close()
	var seenDNS atomic.Bool
	go func() {
		buffer := make([]byte, 2048)
		for {
			n, remote, err := dnsConn.ReadFrom(buffer)
			if err != nil {
				return
			}
			var req dnsmessage.Message
			if req.Unpack(buffer[:n]) != nil || len(req.Questions) != 1 {
				continue
			}
			q := req.Questions[0]
			if q.Name.String() != "through-tunnel.invalid." {
				continue
			}
			seenDNS.Store(true)
			answer := dnsmessage.Message{Header: dnsmessage.Header{ID: req.ID, Response: true, RecursionAvailable: true}, Questions: req.Questions}
			if q.Type == dnsmessage.TypeA {
				answer.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: dnsmessage.ClassINET, TTL: 60}, Body: &dnsmessage.AResource{A: virtualServer.As4()}}}
			}
			if message, err := answer.Pack(); err == nil {
				_, _ = dnsConn.WriteTo(message, remote)
			}
		}
	}()

	data, err := json.Marshal([]any{map[string]any{"type": "wireguard", "server": "127.0.0.1", "port": port, "ip": virtualClient.String(),
		"private-key": base64.StdEncoding.EncodeToString(clientKey.Bytes()), "public-key": base64.StdEncoding.EncodeToString(serverKey.PublicKey().Bytes()),
		"allowed-ips": []string{virtualServer.String() + "/32"},
		"dns":         []string{virtualServer.String()},
	}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func(stdin string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, cli, append([]string{"--dir", dir, "--mihomo", engine, "--json"}, args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		response, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("CLI %v failed: %v %s", args, err, response)
		}
		return response
	}
	defer run("", "stop")
	run(string(data), "import")
	// The native .conf must normalize to the same node and carry DNS over the tunnel.
	conf := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s/32\nDNS = %s\n[Peer]\nPublicKey = %s\nEndpoint = 127.0.0.1:%d\nAllowedIPs = %s/32\n",
		base64.StdEncoding.EncodeToString(clientKey.Bytes()), virtualClient, virtualServer, base64.StdEncoding.EncodeToString(serverKey.PublicKey().Bytes()), port, virtualServer)
	run(conf, "import")
	var nodes []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(run("", "servers", "list"), &nodes); err != nil || len(nodes) != 1 {
		t.Fatal("wireguard inventory", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxyPort := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	run("", "proxy", "create", "--name", "wireguard", "--type", "http", "--port", proxyPort, "--server", nodes[0].ID)
	run("", "start")
	proxy := &url.URL{Scheme: "http", Host: "127.0.0.1:" + proxyPort}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	response, err := client.Get("http://through-tunnel.invalid:8080/")
	if err != nil {
		t.Fatal("no traffic through WireGuard:", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 128))
	if err != nil || string(body) != "wireguard-fixture" || !seenDNS.Load() {
		t.Fatal("unexpected fixture response", response.StatusCode, "remote DNS observed", seenDNS.Load(), err)
	}
}
