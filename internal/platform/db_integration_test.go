//go:build integration

package platform_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/httpapi"
	"secop-radar/internal/platform"
)

// testDatabaseURL follows docs/testing-strategy.md §4: RADAR_TEST_DATABASE_URL,
// or the compose database.
func testDatabaseURL() string {
	if v := os.Getenv("RADAR_TEST_DATABASE_URL"); v != "" {
		return v
	}
	return "postgres://radar:radar@localhost:54329/radar?sslmode=disable"
}

func openDB(t *testing.T, dbURL string) *pgxpool.Pool {
	t.Helper()
	pool, err := platform.OpenDB(t.Context(), dbURL)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// freshDatabase creates an empty database for one test and drops it after, so
// migration tests start from nothing and never touch the shared one.
func freshDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := openDB(t, testDatabaseURL())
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
	// Cleanups run last-in first-out: close the pool, then drop, then close admin.
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	t.Cleanup(pool.Close)
	return pool
}

func migrate(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if err := platform.Migrate(t.Context(), pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
}

func queryStrings(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("collect %q: %v", sql, err)
	}
	return out
}

func columns(t *testing.T, pool *pgxpool.Pool, table string) []string {
	t.Helper()
	return queryStrings(t, pool, `
		SELECT column_name || ' ' || data_type FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1
		ORDER BY ordinal_position LIMIT 100`, table)
}

func TestMigrateCreatesTablesAndExtensions(t *testing.T) {
	pool := freshDatabase(t)
	migrate(t, pool)

	exts := queryStrings(t, pool, `SELECT extname::text FROM pg_extension ORDER BY extname LIMIT 100`)
	for _, want := range []string{"unaccent", "vector"} {
		if !slices.Contains(exts, want) {
			t.Errorf("extension %s missing; installed: %v", want, exts)
		}
	}

	want := map[string][]string{
		"ingest_run": {
			"run_id uuid", "dataset text", "started_at timestamp with time zone",
			"finished_at timestamp with time zone", "status text", "rows_seen integer",
			"rows_changed integer", "watermark timestamp with time zone", "failure_reason text",
			"orphan_contracts integer",
		},
		"buyer": {
			"buyer_id text", "nit text", "name text", "department text", "city text", "level text",
			"row_hash bytea",
		},
		"tender": {
			"tender_id text", "portfolio_id text", "buyer_id text", "title text", "description text",
			"method text", "base_price numeric", "published_at timestamp with time zone",
			"bids_due_at timestamp with time zone", "unspsc text", "unique_bidders integer",
			"awarded boolean", "url text", "source_updated_at timestamp with time zone", "row_hash bytea",
			"awarded_supplier_id text",
		},
	}
	for table, cols := range want {
		if got := columns(t, pool, table); !slices.Equal(got, cols) {
			t.Errorf("%s columns:\n got  %v\n want %v", table, got, cols)
		}
	}
}

func TestIngestRunStatusIsConstrained(t *testing.T) {
	pool := freshDatabase(t)
	migrate(t, pool)
	const insert = `INSERT INTO ingest_run (run_id, dataset, started_at, status) VALUES ($1, 'tenders', now(), $2)`

	if _, err := pool.Exec(t.Context(), insert, uuid.New(), "running"); err != nil {
		t.Fatalf("status running rejected: %v", err)
	}
	_, err := pool.Exec(t.Context(), insert, uuid.New(), "done")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("status done: err = %v, want check_violation 23514", err)
	}
}

func TestTenderBuyerMustExist(t *testing.T) {
	pool := freshDatabase(t)
	migrate(t, pool)
	_, err := pool.Exec(t.Context(),
		`INSERT INTO tender (tender_id, buyer_id, row_hash) VALUES ('CO1.REQ.1', 'no-such-buyer', '\x00')`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("err = %v, want foreign_key_violation 23503", err)
	}
}

// schemaState is everything a second migration run could change: applied
// versions, installed extensions and every public column.
func schemaState(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	var state []string
	state = append(state, queryStrings(t, pool,
		`SELECT version_id::text || ' ' || is_applied::text FROM goose_db_version ORDER BY id LIMIT 1000`)...)
	state = append(state, queryStrings(t, pool,
		`SELECT extname || ' ' || extversion FROM pg_extension ORDER BY extname LIMIT 100`)...)
	state = append(state, queryStrings(t, pool, `
		SELECT table_name || '.' || column_name || ' ' || data_type FROM information_schema.columns
		WHERE table_schema = 'public' ORDER BY table_name, ordinal_position LIMIT 1000`)...)
	return state
}

func TestMigrateTwiceChangesNothing(t *testing.T) {
	pool := freshDatabase(t)
	migrate(t, pool)
	before := schemaState(t, pool)

	migrate(t, pool)

	if after := schemaState(t, pool); !slices.Equal(before, after) {
		t.Fatalf("second Migrate changed the schema:\n before %v\n after  %v", before, after)
	}
}

func TestOpenDBDoesNotEchoPassword(t *testing.T) {
	_, err := platform.OpenDB(t.Context(), "postgres://radar:s3cr3t-pw@localhost:notaport/radar")
	if err == nil {
		t.Fatal("OpenDB accepted a URL with an invalid port")
	}
	if strings.Contains(err.Error(), "s3cr3t-pw") {
		t.Fatalf("error echoes the password: %v", err)
	}
}

func get(t *testing.T, srv *httptest.Server, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return resp.StatusCode, string(body)
}

func serve(t *testing.T, pool *pgxpool.Pool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(httpapi.NewServer(platform.Config{}, httpapi.Deps{DB: pool}).Handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestReadyzFollowsTheDatabase(t *testing.T) {
	up := serve(t, openDB(t, testDatabaseURL()))
	if code, body := get(t, up, "/readyz"); code != http.StatusOK {
		t.Errorf("database up: /readyz = %d %s, want 200", code, body)
	}

	down := serve(t, openDB(t, "postgres://radar:radar@127.0.0.1:1/radar?connect_timeout=1"))
	if code, body := get(t, down, "/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("database down: /readyz = %d %s, want 503", code, body)
	}
}

func TestMetricsExposePoolGauges(t *testing.T) {
	srv := serve(t, openDB(t, testDatabaseURL()))
	get(t, srv, "/readyz")
	_, body := get(t, srv, "/metrics")
	for _, name := range []string{"db_pool_acquired_conns ", "db_pool_max_conns "} {
		if !strings.Contains(body, "\n"+name) {
			t.Errorf("/metrics lacks %s", strings.TrimSpace(name))
		}
	}
}
