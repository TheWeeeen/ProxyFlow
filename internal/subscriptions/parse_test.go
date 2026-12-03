package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

func TestNormalizeAcrossFormats(t *testing.T) {
	uri := "http://EXAMPLE.invalid:8080#example\nhttp://example.invalid:8080#duplicate"
	yaml := "proxies:\n  - {name: test, type: http, server: example.invalid, port: 8080, dialer-proxy: DIRECT}\n"
	asJSON := `{"proxies":[{"name":"example","type":"http","server":"example.invalid","port":8080}]}`
	var id string
	for _, input := range []string{uri, yaml, asJSON, base64.RawStdEncoding.EncodeToString([]byte(uri))} {
		nodes, err := Parse([]byte(input))
		if err != nil || len(nodes) != 1 {
			t.Fatalf("expected one node, got %d: %v", len(nodes), err)
		}
		if id == "" {
			id = nodes[0].ID
		}
		if nodes[0].ID != id || strings.Contains(string(nodes[0].Config), "DIRECT") {
			t.Fatal("unexpected node normalization")
		}
	}
}

func TestPrivateCredentialsStayOutOfOutput(t *testing.T) {
	nodes, err := Parse([]byte("http://user:fixture-only@127.0.0.1:8080#fixture-only"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(nodes)
	if err != nil || strings.Contains(string(b), "fixture-only") {
		t.Fatal("credentials reached display JSON")
	}
	_, err = Parse([]byte("vless://fixture-only"))
	if err == nil || strings.Contains(err.Error(), "fixture-only") {
		t.Fatal("invalid input was accepted or disclosed")
	}
}

func TestRejectNonPublicSubscriptionAddresses(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1", "2002:7f00:1::", "64:ff9b::7f00:1"} {
		if public(netip.MustParseAddr(address)) {
			t.Errorf("%s accepted", address)
		}
	}
	if !public(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public address rejected")
	}
}
