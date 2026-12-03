package mihomo

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"proxyflow/internal/subscriptions"
)

func TestValidateSupportedProtocols(t *testing.T) {
	path := os.Getenv("PROXYFLOW_TEST_MIHOMO")
	if path == "" {
		t.Skip("requires PROXYFLOW_TEST_MIHOMO")
	}
	binary, err := Find(path)
	if err != nil {
		t.Fatal(err)
	}
	const id = "00000000-0000-4000-8000-000000000001"
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	realityKey := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("b", 32)))
	vmess := base64.StdEncoding.EncodeToString([]byte(`{"add":"vmess.invalid","port":443,"id":"` + id + `","net":"ws","tls":"tls"}`))
	cert, _, _ := localCertificate(t)
	inputs := map[string]string{
		"http":           "https://test:fixture-only@http.invalid:443",
		"socks5":         "socks5://socks.invalid:1080",
		"vless":          "vless://" + id + "@vless.invalid:443?security=tls&type=ws&path=%2Ftest",
		"reality":        "vless://" + id + "@reality.invalid:443?security=reality&sni=cover.invalid&fp=chrome&pbk=" + realityKey + "&sid=abcd",
		"vmess":          "vmess://" + vmess,
		"ss":             "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:fixture-only")) + "@ss.invalid:443",
		"trojan":         "trojan://fixture-only@trojan.invalid:443",
		"hysteria2":      "hysteria2://fixture-only@hy.invalid:443",
		"tuic":           "tuic://" + id + ":fixture-only@tuic.invalid:443",
		"wireguard":      `{"proxies":[{"type":"wireguard","server":"wg.invalid","port":51820,"ip":"10.1.0.2","private-key":"` + key + `","public-key":"` + key + `"}]}`,
		"wireguard-conf": "[Interface]\nPrivateKey = " + key + "\nAddress = 10.1.0.2/32\n[Peer]\nPublicKey = " + key + "\nEndpoint = wg.invalid:51820\nAllowedIPs = 0.0.0.0/0\n",
		"anytls":         "anytls://fixture-only@anytls.invalid:443?sni=cover.invalid",
		"xhttp":          "vless://" + id + "@vless.invalid:443?security=tls&type=xhttp&path=%2Ftest&mode=auto",
		"openvpn":        "client\ndev tun\nremote vpn.invalid 1194 udp\n<ca>\n" + cert + "</ca>\n<auth-user-pass>\nfixture\nfixture-only\n</auth-user-pass>\n",
		"sing-box":       `{"outbounds":[{"type":"http","server":"http.invalid","server_port":443,"tls":{"enabled":true}}]}`,
	}
	for protocol, input := range inputs {
		t.Run(protocol, func(t *testing.T) {
			nodes, err := subscriptions.Parse([]byte(input))
			if err != nil || len(nodes) != 1 {
				t.Fatalf("parse failed: %v", err)
			}
			if err := Validate(context.Background(), binary, t.TempDir(), nodes); err != nil {
				t.Fatal(err)
			}
		})
	}
}
