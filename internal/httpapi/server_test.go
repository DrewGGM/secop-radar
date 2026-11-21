package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"secop-radar/internal/platform"
)

type testServer struct {
	handler http.Handler
	logs    *bytes.Buffer
	db      *pgxpool.Pool
}

// downDB is a pool aimed at a port nobody listens on: a database that is down.
// pgxpool connects lazily, so building it needs no server.
func downDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://radar@127.0.0.1:1/radar?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newTestServer(t *testing.T) testServer {
	t.Helper()
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	db := downDB(t)
	return testServer{handler: newHandler(log, prometheus.NewRegistry(), handlerDeps{db: db}), logs: logs, db: db}
}

func (s testServer) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

// lastLog decodes the last JSON line written to the log.
func (s testServer) lastLog(t *testing.T) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(s.logs.String()), "\n")
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
		t.Fatalf("log line is not JSON: %v", err)
	}
	return entry
}

func TestHealthzReturnsOK(t *testing.T) {
	rec := newTestServer(t).get(t, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != `{"status":"ok"}` {
		t.Fatalf("body = %q, want {\"status\":\"ok\"}", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
}

func TestReadyzReturns503WhenDatabaseIsDown(t *testing.T) {
	rec := newTestServer(t).get(t, "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if got := rec.Body.String(); got != `{"status":"unavailable"}` {
		t.Fatalf("body = %q, want {\"status\":\"unavailable\"}", got)
	}
}

func TestRequestLogLine(t *testing.T) {
	s := newTestServer(t)
	rec := s.get(t, "/healthz")
	entry := s.lastLog(t)

	requestID := rec.Header().Get("X-Request-Id")
	if requestID == "" {
		t.Fatal("response has no X-Request-Id")
	}
	want := map[string]any{"request_id": requestID, "route": "/healthz", "method": "GET", "status": float64(200)}
	for key, value := range want {
		if entry[key] != value {
			t.Errorf("log %s = %v, want %v", key, entry[key], value)
		}
	}
	if d, ok := entry["duration_ms"].(float64); !ok || d < 0 {
		t.Errorf("log duration_ms = %v, want a non-negative number", entry["duration_ms"])
	}
}

func TestRequestIDsAreUnique(t *testing.T) {
	s := newTestServer(t)
	first := s.get(t, "/healthz").Header().Get("X-Request-Id")
	second := s.get(t, "/healthz").Header().Get("X-Request-Id")
	if first == second {
		t.Fatalf("two requests share X-Request-Id %q", first)
	}
}

func TestUnknownPathIsLoggedAsUnmatched(t *testing.T) {
	s := newTestServer(t)
	rec := s.get(t, "/no-such-route/12345")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	entry := s.lastLog(t)
	if entry["route"] != "unmatched" || entry["status"] != float64(404) {
		t.Fatalf("log route/status = %v/%v, want unmatched/404", entry["route"], entry["status"])
	}
}

func TestMetricsExposeRequestCounterByRouteCode(t *testing.T) {
	s := newTestServer(t)
	s.get(t, "/healthz")
	s.get(t, "/healthz")
	s.get(t, "/no-such-route")
	body := s.get(t, "/metrics").Body.String()

	for _, line := range []string{
		`http_requests_total{code="200",route="/healthz"} 2`,
		`http_requests_total{code="404",route="unmatched"} 1`,
	} {
		if !strings.Contains(body, line) {
			t.Errorf("metrics lack %q", line)
		}
	}
}

func TestMetricsExposeDurationHistogramByRoute(t *testing.T) {
	s := newTestServer(t)
	s.get(t, "/healthz")
	body := s.get(t, "/metrics").Body.String()
	if !strings.Contains(body, `http_request_duration_seconds_count{route="/healthz"} 1`) {
		t.Errorf("metrics lack the /healthz duration histogram:\n%s", body)
	}
}

func TestMetricsExposePoolGauges(t *testing.T) {
	s := newTestServer(t)
	body := s.get(t, "/metrics").Body.String()
	for _, line := range []string{
		"db_pool_acquired_conns 0",
		"db_pool_max_conns " + strconv.Itoa(int(s.db.Config().MaxConns)),
	} {
		if !strings.Contains(body, line+"\n") {
			t.Errorf("metrics lack %q", line)
		}
	}
}

func TestNewServerKeepsAddressAndServesHandler(t *testing.T) {
	srv := NewServer(platform.Config{HTTPAddr: ":18080"}, Deps{DB: downDB(t)})
	if srv.Addr != ":18080" {
		t.Fatalf("Addr = %q, want :18080", srv.Addr)
	}
	if srv.ReadHeaderTimeout <= 0 || srv.ReadHeaderTimeout > 10*time.Second {
		t.Fatalf("ReadHeaderTimeout = %v, want a bound against slow clients", srv.ReadHeaderTimeout)
	}

	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != `{"status":"ok"}` {
		t.Fatalf("GET /healthz = %d %q", resp.StatusCode, body)
	}
}
