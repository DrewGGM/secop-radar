//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"secop-radar/internal/platform"
	"secop-radar/internal/search"
)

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

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", strings.TrimSpace(sql), err)
	}
}

var now = time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)

// seedCatalog writes one buyer, an open tender with every field, an open one
// with only the required ones, a closed one and one without a due date.
func seedCatalog(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	exec(t, pool, `INSERT INTO buyer (buyer_id, name, department, row_hash)
		VALUES ('B1', 'Alcaldía de Medellín', 'Antioquia', '\x00')`)
	exec(t, pool, `INSERT INTO tender (tender_id, buyer_id, title, description, method, base_price, bids_due_at, url, row_hash) VALUES
		('T-full', 'B1', 'Suministro de papelería', 'Resmas y carpetas', 'Mínima cuantía', 25000000.50, $1, 'https://community.secop.gov.co/x', '\x00'),
		('T-bare', NULL, 'Papelería escolar', NULL, NULL, NULL, $1, NULL, '\x00'),
		('T-closed', 'B1', 'Papelería vencida', NULL, NULL, NULL, $2, NULL, '\x00'),
		('T-undated', 'B1', 'Papelería sin fecha', NULL, NULL, NULL, NULL, NULL, '\x00')`,
		now.AddDate(0, 0, 10), now.AddDate(0, 0, -1))
}

func TestCatalogReadsTenderFields(t *testing.T) {
	pool := freshDatabase(t)
	seedCatalog(t, pool)

	got, err := pgTenderCatalog{pool: pool}.Tenders(t.Context(), []string{"T-full", "T-bare", "T-undated", "T-missing"})
	if err != nil {
		t.Fatalf("Tenders: %v", err)
	}
	due := now.AddDate(0, 0, 10)
	want := map[string]tenderResult{
		"T-full": {
			ID: "T-full", Title: ptr("Suministro de papelería"), Buyer: ptr("Alcaldía de Medellín"),
			Department: ptr("Antioquia"), BasePrice: ptr(25000000.50), BidsDueAt: due,
			Method: ptr("Mínima cuantía"), URL: ptr("https://community.secop.gov.co/x"),
		},
		// Every field the source left empty comes back as nil.
		"T-bare": {ID: "T-bare", Title: ptr("Papelería escolar"), BidsDueAt: due},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Tenders = %+v\nwant      %+v", got, want)
	}
}

func TestCatalogUpdatedAtIsTheLastSuccessfulWatermark(t *testing.T) {
	pool := freshDatabase(t)
	c := pgTenderCatalog{pool: pool}
	if got, err := c.TendersUpdatedAt(t.Context()); err != nil || got != nil {
		t.Fatalf("without runs: TendersUpdatedAt = %v, %v; want nil", got, err)
	}

	older, newer := now.AddDate(0, 0, -3), now.AddDate(0, 0, -2)
	run := `INSERT INTO ingest_run (run_id, dataset, started_at, finished_at, status, watermark) VALUES ($1, $2, $3, $3, $4, $5)`
	exec(t, pool, run, uuid.New(), "tenders", now.Add(-4*time.Hour), "succeeded", newer)
	// Finished later, but each is not a watermark to show: another dataset,
	// a failed run, a run that found nothing new.
	exec(t, pool, run, uuid.New(), "contracts", now.Add(-3*time.Hour), "succeeded", now)
	exec(t, pool, run, uuid.New(), "tenders", now.Add(-2*time.Hour), "failed", nil)
	exec(t, pool, run, uuid.New(), "tenders", now.Add(-time.Hour), "succeeded", nil)
	// Finished before the one above, so it is not the last.
	exec(t, pool, run, uuid.New(), "tenders", now.Add(-5*time.Hour), "succeeded", older)

	got, err := c.TendersUpdatedAt(t.Context())
	if err != nil || got == nil || !got.Equal(newer) {
		t.Fatalf("TendersUpdatedAt = %v, %v; want %v", got, err, newer)
	}
}

func TestContractsUpdatedAtReadsOnlyContractTextRuns(t *testing.T) {
	pool := freshDatabase(t)
	c := pgContractCatalog{pool: pool}
	run := `INSERT INTO ingest_run (run_id, dataset, started_at, finished_at, status, watermark) VALUES ($1, $2, $3, $3, $4, $5)`
	exec(t, pool, run, uuid.New(), "tenders", now.Add(-time.Hour), "succeeded", now)
	if got, err := c.ContractsUpdatedAt(t.Context()); err != nil || got != nil {
		t.Fatalf("without texts runs: ContractsUpdatedAt = %v, %v; want nil", got, err)
	}
	loaded := now.AddDate(0, 0, -3)
	exec(t, pool, run, uuid.New(), "contract_texts", now.Add(-6*time.Hour), "succeeded", loaded)
	if got, err := c.ContractsUpdatedAt(t.Context()); err != nil || got == nil || !got.Equal(loaded) {
		t.Fatalf("ContractsUpdatedAt = %v, %v; want %v", got, err, loaded)
	}
}

func TestSearchTendersAgainstTheDatabase(t *testing.T) {
	pool := freshDatabase(t)
	seedCatalog(t, pool)
	if _, err := search.NewIndexer(pool).Sync(t.Context()); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	exec(t, pool, `INSERT INTO ingest_run (run_id, dataset, started_at, finished_at, status, watermark)
		VALUES ($1, 'tenders', $2, $2, 'succeeded', $3)`, uuid.New(), now, now.Add(-time.Hour))

	log := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	h := newHandler(log, prometheus.NewRegistry(), handlerDeps{
		db:      pool,
		search:  search.NewService(pool, nil, platform.NewClock(&now)),
		catalog: pgTenderCatalog{pool: pool},
	})
	s := apiServer{handler: h}

	rec := s.get(t, "/v1/tenders?q=papeler%C3%ADa&department=antioquia")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", rec.Code, rec.Body)
	}
	got := decode[tenderSearchResponse](t, rec)
	if len(got.Results) != 1 || got.Results[0].ID != "T-full" || *got.Results[0].Buyer != "Alcaldía de Medellín" {
		t.Fatalf("results = %+v, want the open tender of Antioquia only", got.Results)
	}
	if got.Results[0].Ranks["fts"] != 1 || got.Results[0].Score <= 0 {
		t.Errorf("score, ranks = %v, %v; want a positive score at rank 1", got.Results[0].Score, got.Results[0].Ranks)
	}
	if got.Source.UpdatedAt != "2027-01-20T11:00:00Z" {
		t.Errorf("updated_at = %q, want the run's watermark", got.Source.UpdatedAt)
	}

	all := decode[tenderSearchResponse](t, s.get(t, "/v1/tenders?q=papeler%C3%ADa"))
	if len(all.Results) != 2 {
		t.Errorf("without filters: %d results, want the two open tenders", len(all.Results))
	}
}

// TestReadyzWithTheDatabaseUp checks the one documented response that
// TestOpenAPIConformance cannot produce without a database.
func TestReadyzWithTheDatabaseUp(t *testing.T) {
	log := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	s := apiServer{handler: newHandler(log, prometheus.NewRegistry(), handlerDeps{db: freshDatabase(t)})}
	if rec := s.get(t, "/readyz"); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body)
	}
}
