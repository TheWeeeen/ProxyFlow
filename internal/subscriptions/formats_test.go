package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeProfiles(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	cases := map[string]string{
		"wireguard": "[Interface]\nPrivateKey = " + key + "\nAddress = 10.1.0.2/32\nDNS = 1.1.1.1\nPostUp = never-execute-this\n[Peer]\nPublicKey = " + key + "\nAllowedIPs = 0.0.0.0/0\nEndpoint = wg.invalid:51820\n",
		"vless":     `{"outbounds":[{"type":"vless","server":"vless.invalid","server_port":443,"uuid":"00000000-0000-4000-8000-000000000001","tls":{"enabled":true,"server_name":"cover.invalid","reality":{"enabled":true,"public_key":"fixture"}},"transport":{"type":"ws","path":"/test"}}]}`,
		"anytls":    "anytls://fixture-only@anytls.invalid:443?sni=cover.invalid",
		"openvpn":   "client\ndev tun\nremote vpn.invalid 1194 udp\n<ca>\n-----BEGIN CERTIFICATE-----\nfixture\n-----END CERTIFICATE-----\n</ca>\n",
	}
	for kind, input := range cases {
		t.Run(kind, func(t *testing.T) {
			nodes, err := Parse([]byte(input))
			if err != nil || len(nodes) != 1 || nodes[0].Type != kind {
				t.Fatalf("parse %s: %v", kind, err)
			}
			if strings.Contains(string(nodes[0].Config), "never-execute-this") {
				t.Fatal("system hook escaped conversion")
			}
			if kind == "wireguard" && !strings.Contains(string(nodes[0].Config), `"remote-dns-resolve":true`) {
				t.Fatal("DNS must use the WireGuard tunnel")
			}
		})
	}
}

func TestUnsupportedNativeOptionsAreNotSilentlyLost(t *testing.T) {
	input := `{"outbounds":[{"type":"socks","server":"one.invalid","server_port":1080},{"type":"vless","server":"two.invalid","server_port":443,"uuid":"00000000-0000-4000-8000-000000000001","detour":"secret"},{"type":"http","server":"three.invalid","server_port":443,"tls":{"enabled":true,"insecure":true}}]}`
	nodes, report, err := ParsePartial([]byte(input))
	if err != nil || len(nodes) != 1 || report.Rejected != 2 {
		t.Fatalf("partial native import: %d %+v %v", len(nodes), report, err)
	}
	if _, err := Parse([]byte(input)); err == nil {
		t.Fatal("strict import accepted unsupported options")
	}
	for _, input := range []string{
		"client\nremote vpn.invalid 1194\nca /private/ca.pem\n",
		"client\nremote vpn.invalid 1194\nscript-security 2\nup /private/hook.sh\n",
	} {
		if _, err := Parse([]byte(input)); err == nil {
			t.Fatal("external files or hooks accepted")
		}
	}
}

func TestXHTTPSettingsSurviveNormalization(t *testing.T) {
	input := "vless://00000000-0000-4000-8000-000000000001@vless.invalid:443?security=tls&type=xhttp&path=%2Ftest&host=cover.invalid&mode=packet-up"
	nodes, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if json.Unmarshal(nodes[0].Config, &config) != nil {
		t.Fatal("invalid JSON")
	}
	opts, _ := config["xhttp-opts"].(map[string]any)
	if config["network"] != "xhttp" || opts["mode"] != "packet-up" || opts["path"] != "/test" || opts["host"] != "cover.invalid" {
		t.Fatalf("transport settings lost: %v", config)
	}
}
