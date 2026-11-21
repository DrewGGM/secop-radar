package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"secop-radar/internal/search"
)

// quiet sends slog.Default, where WriteError logs, to a buffer for the test.
func quiet(t *testing.T) *bytes.Buffer {
	t.Helper()
	logs := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return logs
}

func TestInternalErrorHasNoDetail(t *testing.T) {
	logs := quiet(t)
	cause := fmt.Errorf("fts search tenders: %w", errors.New(
		`ERROR: syntax error at or near "SELECT" (SQLSTATE 42601) at C:/src/secop-radar/internal/search/fts.go:44 go1.26.3 PostgreSQL 17.2`))
	rec := newAPIServer(t, &fakeSearcher{err: cause}, &fakeCatalog{}).get(t, "/v1/tenders?q=papeleria")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	env := decode[errorBody](t, rec)
	if env.Error.Code != codeInternal || env.Error.Message != internalMessage || env.Error.Details != nil {
		t.Errorf("error = %+v, want INTERNAL with the fixed message and no details", env.Error)
	}
	for _, leak := range []string{"SELECT", "SQLSTATE", "fts.go", "secop-radar", "go1.", "PostgreSQL", "17.2"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("body leaks %q: %s", leak, rec.Body)
		}
	}
	assertCauseLogged(t, logs, rec.Header().Get("X-Request-Id"), cause)
}

// assertCauseLogged checks that the one log line carries the cause under the
// request id the client received.
func assertCauseLogged(t *testing.T, logs *bytes.Buffer, requestID string, cause error) {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("WriteError did not log one JSON line: %v\n%s", err, logs)
	}
	if requestID == "" || entry["request_id"] != requestID {
		t.Errorf("log request_id = %v, want the response's X-Request-Id %q", entry["request_id"], requestID)
	}
	if entry["error"] != cause.Error() || entry["route"] != "/v1/tenders" {
		t.Errorf("log = %v, want the cause and the route", entry)
	}
}

func TestWriteErrorTranslatesKnownErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
		field  string
	}{
		{"argument", invalidArgument("q", "vacío"), http.StatusBadRequest, codeInvalidArgument, "q"},
		{"wrapped argument", fmt.Errorf("parse: %w", invalidArgument("limit", "x")), http.StatusBadRequest, codeInvalidArgument, "limit"},
		{"variant", fmt.Errorf("search: %w", search.ErrInvalidVariant), http.StatusBadRequest, codeInvalidArgument, "variant"},
		{"cursor", fmt.Errorf("search: %w", search.ErrInvalidCursor), http.StatusBadRequest, codeInvalidArgument, "cursor"},
		{"timeout", fmt.Errorf("fts search tenders: timeout: %w", context.DeadlineExceeded), http.StatusServiceUnavailable, codeUpstreamUnavailable, ""},
		{"anything else", errors.New("boom"), http.StatusInternalServerError, codeInternal, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quiet(t)
			rec := httptest.NewRecorder()
			WriteError(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/tenders", nil), tc.err)
			env := decode[errorBody](t, rec)
			if rec.Code != tc.status || env.Error.Code != tc.code || env.Error.Details["field"] != tc.field {
				t.Fatalf("WriteError(%v) = %d %+v, want %d %s field %q", tc.err, rec.Code, env.Error, tc.status, tc.code, tc.field)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
		})
	}
}

func TestWriteErrorLogsOnlyInternalErrors(t *testing.T) {
	logs := quiet(t)
	WriteError(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), invalidArgument("q", "vacío"))
	if logs.Len() != 0 {
		t.Fatalf("a client error was logged as a failure: %s", logs)
	}
}
