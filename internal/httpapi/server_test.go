package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/spud/spudshell/internal/config"
)

type fakePinger struct{ err error }

func (p fakePinger) Ping(context.Context) error { return p.err }

func testServer(pinger fakePinger) *Server {
	return New(&config.Config{APIHost: "127.0.0.1", APIPort: 8080, AppEnv: "test"}, slog.Default(), pinger, BuildInfo{})
}

func TestHealthEndpoints(t *testing.T) {
	server := testServer(fakePinger{})
	for _, path := range []string{"/health/live", "/health/ready"} {
		req := httptest.NewRequest("GET", path, nil)
		res := httptest.NewRecorder()
		server.http.Handler.ServeHTTP(res, req)
		if res.Code != 200 {
			t.Fatalf("%s status = %d", path, res.Code)
		}
	}
	server = testServer(fakePinger{err: errors.New("down")})
	res := httptest.NewRecorder()
	server.http.Handler.ServeHTTP(res, httptest.NewRequest("GET", "/health/live", nil))
	if res.Code != 200 {
		t.Fatal("liveness should not depend on database")
	}
}

func TestReadinessFailsWhenDatabaseUnavailable(t *testing.T) {
	server := testServer(fakePinger{err: errors.New("database down")})
	res := httptest.NewRecorder()
	server.http.Handler.ServeHTTP(res, httptest.NewRequest("GET", "/health/ready", nil))
	if res.Code != 503 {
		t.Fatalf("status = %d, want 503", res.Code)
	}
	if body := res.Body.String(); body != "{\"database\":\"unavailable\",\"status\":\"not_ready\"}\n" {
		t.Fatalf("unexpected body: %s", body)
	}
}
