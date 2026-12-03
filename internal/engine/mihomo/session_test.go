package mihomo

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"proxyflow/internal/domain"
	"proxyflow/internal/subscriptions"
)

func TestControlledProtocolSessions(t *testing.T) {
	binary := os.Getenv("PROXYFLOW_TEST_MIHOMO")
	if binary == "" {
		t.Skip("requires PROXYFLOW_TEST_MIHOMO")
	}
	binary, err := Find(binary)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "via-proxy") }))
	defer endpoint.Close()
	originTLS := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	originTLS.EnableHTTP2 = true
	originTLS.StartTLS()
	defer originTLS.Close()

	certificate, key, pin := localCertificate(t)
	reality, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	upstreamTLS, _ := url.Parse(originTLS.URL)
	const id = "00000000-0000-4000-8000-000000000001"
	const fixture = "test-fixture"
	users := []map[string]any{{"username": "fixture", "uuid": id, "alterId": 0}}
	type scenario struct {
		name, in      string
		input, output map[string]any
	}
	cases := []scenario{
		{"anytls", "anytls", map[string]any{"users": map[string]string{"fixture": fixture}, "certificate": certificate, "private-key": key}, map[string]any{"type": "anytls", "password": fixture, "sni": "fixture.invalid", "fingerprint": pin}},
		{"socks5", "socks", nil, map[string]any{"type": "socks5"}},
		{"ss", "shadowsocks", map[string]any{"cipher": "aes-128-gcm", "password": fixture}, map[string]any{"type": "ss", "cipher": "aes-128-gcm", "password": fixture}},
		{"vless", "vless", map[string]any{"users": users, "certificate": certificate, "private-key": key}, map[string]any{"type": "vless", "uuid": id, "tls": true, "servername": "fixture.invalid", "fingerprint": pin}},
		{"vmess", "vmess", map[string]any{"users": users, "certificate": certificate, "private-key": key}, map[string]any{"type": "vmess", "uuid": id, "alterId": 0, "cipher": "auto", "tls": true, "servername": "fixture.invalid", "fingerprint": pin}},
		{"trojan", "trojan", map[string]any{"users": []map[string]string{{"username": "fixture", "password": fixture}}, "certificate": certificate, "private-key": key}, map[string]any{"type": "trojan", "password": fixture, "sni": "fixture.invalid", "fingerprint": pin}},
		{"hysteria2", "hysteria2", map[string]any{"users": map[string]string{"fixture": fixture}, "certificate": certificate, "private-key": key}, map[string]any{"type": "hysteria2", "password": fixture, "sni": "fixture.invalid", "fingerprint": pin}},
		{"tuic", "tuic", map[string]any{"users": map[string]string{id: fixture}, "certificate": certificate, "private-key": key}, map[string]any{"type": "tuic", "uuid": id, "password": fixture, "sni": "fixture.invalid", "fingerprint": pin, "alpn": []string{"h3"}}},
		{"reality", "vless", map[string]any{"users": users, "reality-config": map[string]any{
			"dest": upstreamTLS.Host, "short-id": []string{"abcd"}, "server-names": []string{"fixture.invalid"}, "private-key": base64.RawURLEncoding.EncodeToString(reality.Bytes()),
		}}, map[string]any{"type": "vless", "uuid": id, "tls": true, "client-fingerprint": "chrome", "servername": "fixture.invalid", "reality-opts": map[string]string{
			"public-key": base64.RawURLEncoding.EncodeToString(reality.PublicKey().Bytes()), "short-id": "abcd",
		}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := freePort(t)
			if tc.name == "tuic" || tc.name == "hysteria2" {
				l, err := net.ListenPacket("udp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				port = l.LocalAddr().(*net.UDPAddr).Port
				l.Close()
			}
			listener := map[string]any{"name": "fixture", "type": tc.in, "listen": "127.0.0.1", "port": port}
			for key, value := range tc.input {
				listener[key] = value
			}
			dir := t.TempDir()
			cfg, err := json.Marshal(map[string]any{"log-level": "silent", "listeners": []any{listener}, "rules": []string{"MATCH,DIRECT"}})
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "fixture.json")
			if err := os.WriteFile(file, cfg, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			verify := exec.CommandContext(ctx, binary, "-d", dir, "-f", file, "-t")
			if err := verify.Run(); err != nil {
				t.Fatal("local fixture config:", err)
			}
			process := exec.CommandContext(ctx, binary, "-d", dir, "-f", file)
			if err := process.Start(); err != nil {
				t.Fatal(err)
			}
			stopped := false
			defer func() {
				if !stopped {
					process.Process.Kill()
					process.Wait()
				}
			}()
			tc.output["server"] = "127.0.0.1"
			tc.output["port"] = port
			raw, _ := json.Marshal([]any{tc.output})
			nodes, err := subscriptions.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			e, err := New(binary, dir)
			if err != nil {
				t.Fatal(err)
			}
			defer e.Close()
			tcp := freePort(t)
			if err := e.Apply(ctx, domain.Inventory{Servers: nodes, Profiles: []domain.Profile{{Name: "fixture", Address: "127.0.0.1", Type: "http", Port: tcp, ServerID: nodes[0].ID, Enabled: true}}}); err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(6 * time.Second)
			for {
				if bodyVia(ctx, tcp, endpoint.URL) == "via-proxy" {
					break
				}
				if time.Now().After(until) {
					t.Fatal("no application data over controlled VPN session")
				}
				time.Sleep(100 * time.Millisecond)
			}
			if tc.name == "trojan" {
				tc.output["fingerprint"] = fmt.Sprintf("%064x", 42)
				wrong, _ := json.Marshal([]any{tc.output})
				badNodes, err := subscriptions.Parse(wrong)
				if err != nil {
					t.Fatal(err)
				}
				if err := e.Apply(ctx, domain.Inventory{Servers: badNodes, Profiles: []domain.Profile{{Name: "fixture", Address: "127.0.0.1", Type: "http", Port: tcp, ServerID: badNodes[0].ID, Enabled: true}}}); err != nil {
					t.Fatal(err)
				}
				if bodyVia(ctx, tcp, endpoint.URL) != "" {
					t.Fatal("accepted a certificate with the wrong pin")
				}
			}
			process.Process.Kill()
			process.Wait()
			stopped = true
			if bodyVia(ctx, tcp, endpoint.URL) != "" {
				t.Fatal("traffic reached origin after fixture stopped")
			}
		})
	}
}

func bodyVia(ctx context.Context, port int, target string) string {
	proxy := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(port)}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ""
	}
	response, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(response.Body, 100))
	return string(b)
}

func localCertificate(t *testing.T) (string, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fixture.invalid"},
		DNSNames: []string{"fixture.invalid"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk})), fmt.Sprintf("%x", sha256.Sum256(der))
}
