package domain

import "testing"

func TestNormalizeTraffic(t *testing.T) {
	for _, tc := range []struct{ kind, value, want string }{
		{"domain-suffix", "*.YouTube.COM.", "youtube.com"},
		{"domain", "youtubei.googleapis.com", "youtubei.googleapis.com"},
		{"ip-cidr", "203.0.113.8", "203.0.113.8/32"},
		{"ip-cidr", "203.0.113.8/24", "203.0.113.0/24"},
		{"ip-cidr", "2001:db8::1", "2001:db8::1/128"},
		{"process-name", "Discord.exe", "Discord.exe"},
	} {
		got, err := NormalizeTraffic(TrafficConfig{Enabled: true, Rules: []TrafficRule{{Kind: tc.kind, Value: tc.value, Profile: "test"}}})
		if err != nil || got.Rules[0].Value != tc.want {
			t.Fatalf("%s: %v %v", tc.value, got, err)
		}
	}
	for _, r := range []TrafficRule{
		{Kind: "domain", Value: "youtube.com,DIRECT"}, {Kind: "domain", Value: "https://youtube.com"},
		{Kind: "domain-suffix", Value: "*"}, {Kind: "domain", Value: "127.0.0.1"},
		{Kind: "ip-cidr", Value: "0.0.0.0/0"}, {Kind: "ip-cidr", Value: "::/0"},
		{Kind: "process-name", Value: "C:\\Discord.exe"}, {Kind: "process-name", Value: "Discord.exe\nMATCH,DIRECT"},
		{Kind: "MATCH", Value: "DIRECT"},
	} {
		r.Profile = "test"
		if _, err := NormalizeTraffic(TrafficConfig{Rules: []TrafficRule{r}}); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if _, err := NormalizeTraffic(TrafficConfig{Enabled: true}); err == nil {
		t.Fatal("enabled empty rules")
	}
	dup := TrafficRule{Kind: "domain", Value: "a.invalid", Profile: "test"}
	if _, err := NormalizeTraffic(TrafficConfig{Rules: []TrafficRule{dup, dup}}); err == nil {
		t.Fatal("duplicate accepted")
	}
}
