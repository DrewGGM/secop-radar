package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"secop-radar/internal/platform"
)

type testServer struct {
	handler http.Handler
	logs    *bytes.Buffer
}

func newTestServer() testServer {
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	return testServer{handler: newHandler(log, prometheus.NewRegistry()), logs: logs}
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
	rec := newTestServer().get(t, "/healthz")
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

func TestReadyzReturnsOK(t *testing.T) {
	rec := newTestServer().get(t, "/readyz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRequestLogLine(t *testing.T) {
	s := newTestServer()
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
	s := newTestServer()
	first := s.get(t, "/healthz").Header().Get("X-Request-Id")
	second := s.get(t, "/healthz").Header().Get("X-Request-Id")
	if first == second {
		t.Fatalf("two requests share X-Request-Id %q", first)
	}
}

func TestUnknownPathIsLoggedAsUnmatched(t *testing.T) {
	s := newTestServer()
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
	s := newTestServer()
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
	s := newTestServer()
	s.get(t, "/readyz")
	body := s.get(t, "/metrics").Body.String()
	if !strings.Contains(body, `http_request_duration_seconds_count{route="/readyz"} 1`) {
		t.Errorf("metrics lack the /readyz duration histogram:\n%s", body)
	}
}

func TestNewServerServesOnConfiguredAddress(t *testing.T) {
	srv := NewServer(platform.Config{HTTPAddr: ":18080"}, Deps{})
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
