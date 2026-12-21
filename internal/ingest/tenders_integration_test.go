//go:build integration

package ingest

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/catalog"
	"secop-radar/internal/platform"
	"secop-radar/internal/socrata"
)

// syntheticDoc is a made-up number in the injected row; the real recorded
// page carries no document in its free text.
const syntheticDoc = "1.098.765.432"

// testDatabaseURL follows docs/testing-strategy.md §4: RADAR_TEST_DATABASE_URL,
// or the compose database.
func testDatabaseURL() string {
	if v := os.Getenv("RADAR_TEST_DATABASE_URL"); v != "" { //nolint:forbidigo // testing-strategy §4 names this variable for tests, outside platform.Config
		return v
	}
	return "postgres://radar:radar@localhost:54329/radar?sslmode=disable"
}

// freshDatabase creates a migrated database for one test and drops it after.
func freshDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin, err := platform.OpenDB(t.Context(), testDatabaseURL())
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(admin.Close)
	name := "radar_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+ident); err != nil {
		t.Fatalf("create database: %v", err)
	}
	u, err := url.Parse(testDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := platform.OpenDB(t.Context(), u.String())
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	t.Cleanup(pool.Close)
	if err := platform.Migrate(t.Context(), pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return pool
}

// fakeSource serves one page of rows as the SODA API would to a keyset walk,
// and records each request's query: the dated phase gets the rows with a
// date, the undated phase the rest, each with the system id the walk breaks
// ties with.
type fakeSource struct {
	rows    []map[string]any
	status  int
	body    string
	queries []url.Values
	calls   atomic.Int32
}

func (f *fakeSource) start(t *testing.T) *socrata.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		f.queries = append(f.queries, r.URL.Query())
		if f.status != 0 {
			http.Error(w, cmp.Or(f.body, "bad query"), f.status)
			return
		}
		undated := strings.Contains(r.URL.Query().Get("$where"), " IS NULL")
		page := []map[string]any{}
		for i, row := range f.rows {
			_, dated := row["fecha_de_ultima_publicaci"]
			if _, ok := row["ultima_actualizacion"]; ok {
				dated = true
			}
			if dated != undated {
				row = maps.Clone(row)
				row[":id"] = fmt.Sprintf("row-%04d", i)
				page = append(page, row)
			}
		}
		if err := json.NewEncoder(w).Encode(page); err != nil {
			t.Errorf("encode page: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	return socrata.New(socrata.Options{BaseURL: srv.URL})
}

// pageWithDocument is the recorded page with a synthetic document injected
// in one description, the risk this task mitigates.
func pageWithDocument(t *testing.T) []map[string]any {
	t.Helper()
	rows := recordedRows(t)
	rows[3]["descripci_n_del_procedimiento"] = "Servicios del contratista identificado con C.C. " + syntheticDoc + " de Pasto"
	return rows
}

var since = time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC)

func deps(pool *pgxpool.Pool, client *socrata.Client, rawDir string) Deps {
	d := Deps{Socrata: client, Catalog: catalog.NewStore(pool), RawDir: rawDir}
	d.Config.Datasets = map[string]string{"tenders": "p6dx-8zbt", "contracts": "jbjy-vk9h"}
	d.Config.PseudonymKey = testKey
	return d
}

func count(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestRunIngestsRecordedPage(t *testing.T) {
	pool := freshDatabase(t)
	src := &fakeSource{rows: pageWithDocument(t)}
	rawDir := t.TempDir()
	rep, err := Run(t.Context(), deps(pool, src.start(t), rawDir), Options{Dataset: DatasetTenders, Since: since})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Status != statusSucceeded || rep.RowsSeen != 20 || rep.RowsChanged != 20 {
		t.Errorf("report = %+v, want succeeded with 20 rows seen and changed", rep)
	}
	if rep.RunID.Version() != 7 {
		t.Errorf("run id %s is version %d; raw directories sort by time only with UUIDv7", rep.RunID, rep.RunID.Version())
	}
	assertQuery(t, src.queries[0])
	if n := count(t, pool, "tender"); n != 20 {
		t.Errorf("tender rows = %d, want 20", n)
	}
	assertRun(t, pool, rep.RunID, statusSucceeded, 20, 20)
	assertWatermark(t, pool, rep.RunID, src.rows)

	rawFile := filepath.Join(rawDir, "tenders", rep.RunID.String(), "0.ndjson.gz")
	raw, err := readRawFile(rawFile)
	if err != nil {
		t.Fatalf("raw file: %v", err)
	}
	if !jsonEqual(t, raw, transform(DatasetTenders, src.rows)) {
		t.Error("the raw file is not the transformed page")
	}
	assertNoDocument(t, pool, rawFile)
}

// assertQuery checks the first request of a tenders run: the allowlist and
// the system id, in date order from since (Bogotá local time), from the first
// row, never by offset.
func assertQuery(t *testing.T, q url.Values) {
	t.Helper()
	if q.Get("$select") != strings.Join(append(Allowlist(DatasetTenders), ":id"), ",") ||
		q.Get("$order") != "fecha_de_ultima_publicaci,:id" || q.Get("$offset") != "0" ||
		q.Get("$where") != "fecha_de_ultima_publicaci IS NOT NULL AND fecha_de_ultima_publicaci >= '2026-11-18T00:00:00.000'" {
		t.Errorf("query = %v", q)
	}
}

func assertRun(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status string, seen, changed int) {
	t.Helper()
	var gotStatus, dataset string
	var gotSeen, gotChanged int
	var finished bool
	err := pool.QueryRow(t.Context(), `SELECT status, dataset, rows_seen, rows_changed, finished_at IS NOT NULL
		FROM ingest_run WHERE run_id = $1`, id).Scan(&gotStatus, &dataset, &gotSeen, &gotChanged, &finished)
	if err != nil {
		t.Fatalf("ingest_run %s: %v", id, err)
	}
	if gotStatus != status || dataset != "tenders" || gotSeen != seen || gotChanged != changed || !finished {
		t.Errorf("ingest_run = (%s, %s, %d, %d, finished %v), want (%s, tenders, %d, %d, finished)",
			gotStatus, dataset, gotSeen, gotChanged, finished, status, seen, changed)
	}
}

func assertWatermark(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, rows []map[string]any) {
	t.Helper()
	newest := ""
	for _, r := range rows {
		newest = max(newest, r["fecha_de_ultima_publicaci"].(string))
	}
	want, err := time.ParseInLocation(floatingLayout, newest, bogota)
	if err != nil {
		t.Fatal(err)
	}
	var got time.Time
	if err := pool.QueryRow(t.Context(), `SELECT watermark FROM ingest_run WHERE run_id = $1`, id).Scan(&got); err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if !got.Equal(want) {
		t.Errorf("watermark = %v, want %v", got, want)
	}
}

// assertNoDocument looks for the injected number, with or without its dots,
// in every text column of tender and buyer and in the decompressed raw file.
func assertNoDocument(t *testing.T, pool *pgxpool.Pool, rawFile string) {
	t.Helper()
	plain := strings.ReplaceAll(syntheticDoc, ".", "")
	var hits int
	err := pool.QueryRow(t.Context(), `
		SELECT (SELECT count(*) FROM tender t WHERE t::text LIKE '%' || $1 || '%' OR t::text LIKE '%' || $2 || '%')
		     + (SELECT count(*) FROM buyer b WHERE b::text LIKE '%' || $1 || '%' OR b::text LIKE '%' || $2 || '%')`,
		syntheticDoc, plain).Scan(&hits)
	if err != nil {
		t.Fatalf("search document: %v", err)
	}
	if hits != 0 {
		t.Errorf("the document reached %d database rows", hits)
	}
	f, err := os.Open(rawFile) //nolint:gosec // a path under t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(syntheticDoc)) || bytes.Contains(b, []byte(plain)) {
		t.Error("the document reached the raw file")
	}
	if !bytes.Contains(b, []byte("C.C. [DOC] de Pasto")) {
		t.Error("the raw file lost the scrubbed description")
	}
}

func TestRunTwiceChangesNothing(t *testing.T) {
	pool := freshDatabase(t)
	src := &fakeSource{rows: pageWithDocument(t)}
	d := deps(pool, src.start(t), t.TempDir())
	o := Options{Dataset: DatasetTenders, Since: since}
	if _, err := Run(t.Context(), d, o); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	second, err := Run(t.Context(), d, o)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if n := count(t, pool, "tender"); n != 20 {
		t.Errorf("tender rows = %d after two runs, want 20", n)
	}
	if second.RowsSeen != 20 || second.RowsChanged != 0 {
		t.Errorf("second report = %+v, want 20 seen and 0 changed", second)
	}
	assertRun(t, pool, second.RunID, statusSucceeded, 20, 0)
	if n := count(t, pool, "ingest_run"); n != 2 {
		t.Errorf("ingest_run rows = %d, want one per run", n)
	}
}

func TestRunRewritesOnlyChangedRows(t *testing.T) {
	pool := freshDatabase(t)
	src := &fakeSource{rows: pageWithDocument(t)}
	d := deps(pool, src.start(t), t.TempDir())
	o := Options{Dataset: DatasetTenders, Since: since}
	if _, err := Run(t.Context(), d, o); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	src.rows[0]["nombre_del_procedimiento"] = "Título corregido por la entidad"
	rep, err := Run(t.Context(), d, o)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if rep.RowsChanged != 1 {
		t.Errorf("RowsChanged = %d, want 1", rep.RowsChanged)
	}
	var title string
	if err := pool.QueryRow(t.Context(), `SELECT title FROM tender WHERE tender_id = $1 LIMIT 1`, src.rows[0]["id_del_proceso"]).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Título corregido por la entidad" {
		t.Errorf("title = %q, want the corrected one", title)
	}
}

func TestRunFromRawRebuildsTables(t *testing.T) {
	src := &fakeSource{rows: pageWithDocument(t)}
	client := src.start(t)
	first := freshDatabase(t)
	rawDir := t.TempDir()
	rep, err := Run(t.Context(), deps(first, client, rawDir), Options{Dataset: DatasetTenders, Since: since})
	if err != nil {
		t.Fatalf("API Run: %v", err)
	}
	rebuilt := freshDatabase(t)
	runDir := filepath.Join(rawDir, "tenders", rep.RunID.String())
	fromRaw, err := Run(t.Context(), deps(rebuilt, client, t.TempDir()), Options{Dataset: DatasetTenders, FromRaw: runDir})
	if err != nil {
		t.Fatalf("from-raw Run: %v", err)
	}
	if calls := src.calls.Load(); calls != 2 {
		t.Errorf("source calls = %d, want only the API run's dated and undated pages", calls)
	}
	if fromRaw.RowsSeen != 20 || fromRaw.RowsChanged != 20 {
		t.Errorf("from-raw report = %+v, want 20 rows rebuilt", fromRaw)
	}
	for _, q := range []string{
		`SELECT tender_id || ':' || encode(row_hash, 'hex') FROM tender ORDER BY 1 LIMIT 1000`,
		`SELECT buyer_id || ':' || encode(row_hash, 'hex') FROM buyer ORDER BY 1 LIMIT 1000`,
	} {
		if a, b := column(t, first, q), column(t, rebuilt, q); !slices.Equal(a, b) || len(a) == 0 {
			t.Errorf("%s: rebuilt %v, want %v", q, b, a)
		}
	}
}

// TestRunFromRawKeepsNewestVersion loads a newer raw directory before an older
// one, as a rebuild that walks the directories out of order would.
func TestRunFromRawKeepsNewestVersion(t *testing.T) {
	pool := freshDatabase(t)
	older, newer := t.TempDir(), t.TempDir()
	page := func(title, updated string) []map[string]any {
		return []map[string]any{{"id_del_proceso": "CO1.REQ.1", "nombre_del_procedimiento": title, "fecha_de_ultima_publicaci": updated}}
	}
	if err := errors.Join(writeRawPage(older, 0, page("Título viejo", "2026-11-16T08:00:00")),
		writeRawPage(newer, 0, page("Título nuevo", "2026-11-18T08:00:00"))); err != nil {
		t.Fatal(err)
	}
	var reps []Report
	for _, dir := range []string{newer, older} {
		rep, err := Run(t.Context(), deps(pool, nil, ""), Options{Dataset: DatasetTenders, FromRaw: dir})
		if err != nil {
			t.Fatalf("from-raw Run of %s: %v", dir, err)
		}
		reps = append(reps, rep)
	}
	var title string
	if err := pool.QueryRow(t.Context(), `SELECT title FROM tender WHERE tender_id = 'CO1.REQ.1' LIMIT 1`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Título nuevo" || reps[1].RowsChanged != 0 {
		t.Errorf("title = %q after loading the older directory (%d changed), want the newer one kept", title, reps[1].RowsChanged)
	}
}

func column(t *testing.T, pool *pgxpool.Pool, q string) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRunFailsOnRowThatBreaksTheSchema(t *testing.T) {
	pool := freshDatabase(t)
	src := &fakeSource{rows: pageWithDocument(t)}
	src.rows[5]["precio_base"] = "sin valor"
	rep, err := Run(t.Context(), deps(pool, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, Since: since})
	if err == nil || !strings.Contains(rep.FailureReason, "precio_base") || strings.Contains(rep.FailureReason, "sin valor") {
		t.Fatalf("Run = %v, report %+v; want a failure naming the column, not its value", err, rep)
	}
	if n := count(t, pool, "tender"); n != 0 {
		t.Errorf("tender rows = %d, want none from a page that failed to map", n)
	}
}
