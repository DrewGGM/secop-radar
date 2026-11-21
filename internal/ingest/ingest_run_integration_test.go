//go:build integration

package ingest

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRunRefusesWhileAnotherRunHoldsTheLock(t *testing.T) {
	pool := freshDatabase(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(t.Context(), tryLockSQL, "tenders").Scan(&locked); err != nil || !locked {
		t.Fatalf("take lock: %v %v", locked, err)
	}
	src := &fakeSource{rows: pageWithDocument(t)}
	_, err = Run(t.Context(), deps(pool, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, Since: since})
	if !errors.Is(err, errBusy) {
		t.Errorf("Run = %v, want errBusy", err)
	}
	if n := count(t, pool, "ingest_run"); n != 0 || src.calls.Load() != 0 {
		t.Errorf("a refused run wrote %d ingest_run rows and made %d calls", n, src.calls.Load())
	}
}

func TestRunRecordsFailure(t *testing.T) {
	pool := freshDatabase(t)
	src := &fakeSource{status: http.StatusBadRequest}
	rep, err := Run(t.Context(), deps(pool, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, Since: since})
	if err == nil {
		t.Fatal("Run succeeded against a failing source")
	}
	if rep.Status != statusFailed || !strings.Contains(rep.FailureReason, "status 400") {
		t.Errorf("report = %+v, want failed with the source status", rep)
	}
	assertRun(t, pool, rep.RunID, statusFailed, 0, 0)
	var reason string
	if err := pool.QueryRow(t.Context(), `SELECT failure_reason FROM ingest_run WHERE run_id = $1`, rep.RunID).Scan(&reason); err != nil || reason != rep.FailureReason {
		t.Errorf("failure_reason = %q (%v), want %q", reason, err, rep.FailureReason)
	}
}

func TestRunRecordsFailureQuotingABrokenBody(t *testing.T) {
	pool := freshDatabase(t)
	// The error quotes the first 512 bytes of the body: a NUL and half an "ñ",
	// neither of which PostgreSQL text accepts.
	src := &fakeSource{status: http.StatusBadRequest, body: "\x00" + strings.Repeat("x", 510) + "ñ"}
	rep, err := Run(t.Context(), deps(pool, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, Since: since})
	if err == nil || strings.Contains(err.Error(), "record run end") {
		t.Fatalf("Run = %v, want a failure recorded in ingest_run", err)
	}
	assertRun(t, pool, rep.RunID, statusFailed, 0, 0)
}

// TestRunFailedMidwayLeavesNoWatermark fails after one page was loaded: the
// newest date seen so far is not a point a later run may resume from.
func TestRunFailedMidwayLeavesNoWatermark(t *testing.T) {
	pool := freshDatabase(t)
	dir := t.TempDir()
	if err := writeRawPage(dir, 0, transform(DatasetTenders, pageWithDocument(t))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1.ndjson.gz"), []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(t.Context(), deps(pool, nil, ""), Options{Dataset: DatasetTenders, FromRaw: dir})
	if err == nil {
		t.Fatal("Run succeeded over a broken raw file")
	}
	assertRun(t, pool, rep.RunID, statusFailed, 20, 20)
	var hasWatermark bool
	if err := pool.QueryRow(t.Context(), `SELECT watermark IS NOT NULL FROM ingest_run WHERE run_id = $1`, rep.RunID).Scan(&hasWatermark); err != nil {
		t.Fatal(err)
	}
	if hasWatermark {
		t.Error("a failed run left a watermark")
	}
}

func TestRunClosesAbandonedRuns(t *testing.T) {
	pool := freshDatabase(t)
	dead := uuid.New()
	if _, err := pool.Exec(t.Context(), startRunSQL, dead, "tenders"); err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{rows: pageWithDocument(t)}
	if _, err := Run(t.Context(), deps(pool, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, Since: since}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var status, reason string
	err := pool.QueryRow(t.Context(), `SELECT status, failure_reason FROM ingest_run
		WHERE run_id = $1 AND finished_at IS NOT NULL`, dead).Scan(&status, &reason)
	if err != nil || status != statusFailed || reason != "abandoned" {
		t.Errorf("abandoned run = (%q, %q, %v), want failed and abandoned", status, reason, err)
	}
}
