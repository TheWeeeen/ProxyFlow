package supervisor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/storage"
	"proxyflow/internal/subscriptions"
)

func TestEditSubscriptionScheduleWithoutDownloading(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	nodes, err := subscriptions.Parse([]byte("http://fixture.invalid:1234"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Import(ctx, domain.Subscription{Name: "provider", URL: "https://fixture.invalid/sub", Interval: 24 * time.Hour}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerAPI(mux, application.Service{Store: store}, &eventLog{})
	for _, tc := range []struct {
		body   string
		status int
	}{{`{"interval_minutes":60}`, 204}, {`{"interval_minutes":0}`, 422}, {`{"interval_minutes":43201}`, 422}} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("PUT", "/api/sources/provider", strings.NewReader(tc.body)))
		if response.Code != tc.status {
			t.Fatalf("status %d, want %d", response.Code, tc.status)
		}
	}
	items, err := store.Subscriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range items {
		if s.Name == "provider" && s.Interval != time.Hour {
			t.Fatal("schedule did not persist")
		}
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("GET", "/api/sources", nil))
	if !strings.Contains(response.Body.String(), `"interval_minutes":60`) || strings.Contains(response.Body.String(), "fixture.invalid/sub") {
		t.Fatal("schedule absent or private URL disclosed")
	}
}
