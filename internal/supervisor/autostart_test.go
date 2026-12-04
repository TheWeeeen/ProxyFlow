package supervisor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
)

type startupFixture struct {
	enabled  bool
	fail     bool
	readFail bool
}

func (s *startupFixture) State() (domain.AutostartState, error) {
	if s.readFail {
		return domain.AutostartState{}, errors.New("startup unavailable")
	}
	return domain.AutostartState{Supported: true, Enabled: s.enabled}, nil
}
func (s *startupFixture) Set(value bool) error {
	if s.fail {
		return errors.New("startup unavailable")
	}
	s.enabled = value
	return nil
}

func TestAutostartAPI(t *testing.T) {
	fixture := &startupFixture{}
	mux := http.NewServeMux()
	registerAutostartAPI(mux, application.Service{Autostart: fixture}, &eventLog{})
	for _, body := range []string{`{"enabled":true}`, `{"enabled":false}`} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("PUT", "/api/autostart", strings.NewReader(body)))
		if response.Code != 204 {
			t.Fatal(response.Code, response.Body.String())
		}
		response = httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("GET", "/api/autostart", nil))
		if response.Code != 200 || !strings.Contains(response.Body.String(), strings.TrimSuffix(strings.TrimPrefix(body, "{"), "}")) {
			t.Fatal("toggle did not persist", response.Body.String())
		}
	}
	fixture.fail = true
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("PUT", "/api/autostart", strings.NewReader(`{"enabled":true}`)))
	if response.Code != 422 || fixture.enabled {
		t.Fatal("failed mutation changed state")
	}
	fixture.readFail = true
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("GET", "/api/autostart", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"supported":false`) {
		t.Fatal("optional OS setting broke dashboard")
	}
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"true"}`} {
		response = httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("PUT", "/api/autostart", strings.NewReader(body)))
		if response.Code < 400 {
			t.Fatal("accepted invalid settings")
		}
	}
}

func TestAutostartUnsupported(t *testing.T) {
	mux := http.NewServeMux()
	registerAutostartAPI(mux, application.Service{}, &eventLog{})
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("GET", "/api/autostart", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"supported":false`) {
		t.Fatal(response.Body.String())
	}
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("PUT", "/api/autostart", strings.NewReader(`{"enabled":true}`)))
	if response.Code != 422 {
		t.Fatal("enabled unsupported startup")
	}
}
