package discovery

import (
	"context"
	"fmt"
	"proxyflow/internal/subscriptions"
	"strings"
	"testing"
	"time"
)

func TestPublicSources(t *testing.T) {
	got, err := GitHubFile("owner/repo", "main", "subscriptions/mihomo.yaml")
	if err != nil || got != "https://raw.githubusercontent.com/owner/repo/main/subscriptions/mihomo.yaml" {
		t.Fatal(got, err)
	}
	for _, path := range []string{"../fixture", "foo/%2fbar", "one//two"} {
		if _, err := GitHubFile("owner/repo", "main", path); err == nil {
			t.Fatal(path)
		}
	}
	for _, url := range []string{"http://example.invalid/list", "https://example.invalid/list?key=fixture", "https://fixture@example.invalid/list"} {
		if _, err := PublicURL(url); err == nil {
			t.Fatal(url)
		}
	}
}

func TestDiscoveryPinsPublicEndpointsAndDropsPrivate(t *testing.T) {
	nodes, err := subscriptions.Parse([]byte("http://127.0.0.1:80\nhttp://8.8.8.8:80\nhttp://[::1]:80\nhttp://8.8.8.8:80#duplicate"))
	if err != nil {
		t.Fatal(err)
	}
	usable, err := PinNodes(context.Background(), nodes)
	if err != nil || len(usable) != 1 || usable[0].ID != nodes[1].ID {
		t.Fatal("public endpoint filter", err)
	}
}

func TestDiscoveryPinsMoreThan256UniqueNodes(t *testing.T) {
	var data strings.Builder
	for port := 10000; port < 10300; port++ {
		fmt.Fprintf(&data, "http://8.8.8.8:%d\n", port)
	}
	nodes, err := subscriptions.Parse([]byte(data.String()))
	if err != nil {
		t.Fatal(err)
	}
	usable, err := PinNodes(context.Background(), nodes)
	if err != nil || len(usable) != 300 {
		t.Fatalf("accepted %d of 300: %v", len(usable), err)
	}
}

func TestRepositoryDirectoryDoesNotTrustSuppliedDownloadURLs(t *testing.T) {
	rows := []byte(`[{"type":"dir","path":"nested"},{"type":"file","path":"lists/proxies.yaml","download_url":"https://127.0.0.1/"},{"type":"file","path":"README.md"}]`)
	sources, err := directorySources(rows, "public", "owner/repo", "main", time.Hour)
	if err != nil || len(sources) != 1 || sources[0].URL != "https://raw.githubusercontent.com/owner/repo/main/lists/proxies.yaml" || !sources[0].Public {
		t.Fatal(sources, err)
	}
}
