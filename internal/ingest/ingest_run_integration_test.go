//go:build integration

package ingest

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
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

// runWatermarkIsNewest reports whether the run kept as its watermark the
// newest date it loaded; it fails the test on a NULL watermark.
func runWatermarkIsNewest(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) (kept, isNull bool) {
	t.Helper()
	err := pool.QueryRow(t.Context(), `SELECT coalesce(watermark = (SELECT max(source_updated_at) FROM tender), false),
		watermark IS NULL FROM ingest_run WHERE run_id = $1`, id).Scan(&kept, &isNull)
	if err != nil {
		t.Fatal(err)
	}
	return kept, isNull
}

// TestRunFailedMidwayKeepsItsWatermark fails on the request after one page
// was loaded: rows arrive in date order, so the newest date loaded is where
// the next run resumes from.
func TestRunFailedMidwayKeepsItsWatermark(t *testing.T) {
	pool := freshDatabase(t)
	rows := pageWithDocument(t)
	for i, r := range rows {
		r[":id"] = fmt.Sprintf("row-%04d", i)
	}
	src := &scriptedSource{pages: [][]map[string]any{rows}, failAt: 2}
	rep, err := Run(t.Context(), deps(pool, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, Since: since})
	if err == nil {
		t.Fatal("Run succeeded over a failing source")
	}
	assertRun(t, pool, rep.RunID, statusFailed, 20, 20)
	if kept, _ := runWatermarkIsNewest(t, pool, rep.RunID); !kept {
		t.Error("the failed run did not keep the newest date it loaded as its watermark")
	}
}

// TestRunFromRawFailedMidwayLeavesNoWatermark: a raw directory written
// before T-014 holds its pages in id order, so a failed rebuild leaves no
// point to resume from.
func TestRunFromRawFailedMidwayLeavesNoWatermark(t *testing.T) {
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
	if _, isNull := runWatermarkIsNewest(t, pool, rep.RunID); !isNull {
		t.Error("a failed rebuild from raw files left a watermark")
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
