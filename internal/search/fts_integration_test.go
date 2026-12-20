//go:build integration

package search

import (
	"context"
	"encoding/hex"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/platform"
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

// now is the clock of every search in these tests, unless a test says otherwise.
var now = time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)

func days(n int) *time.Time {
	at := now.AddDate(0, 0, n)
	return &at
}

// seedTender is one catalog row; a nil Due means the source gave no due date.
type seedTender struct {
	ID, Buyer, Title, Description, Method, UNSPSC string
	Price                                         float64
	Due                                           *time.Time
}

// seed writes buyers (id → department) and tenders straight to the catalog
// tables and indexes them.
func seed(t *testing.T, pool *pgxpool.Pool, buyers map[string]string, tenders []seedTender) {
	t.Helper()
	for id, department := range buyers {
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO buyer (buyer_id, department, row_hash) VALUES ($1, $2, '\x00')`, id, department); err != nil {
			t.Fatalf("insert buyer %s: %v", id, err)
		}
	}
	for _, tn := range tenders {
		if _, err := pool.Exec(t.Context(), `
			INSERT INTO tender (tender_id, buyer_id, title, description, method, unspsc, base_price, bids_due_at, row_hash)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '\x00')`,
			tn.ID, tn.Buyer, tn.Title, tn.Description, tn.Method, tn.UNSPSC, tn.Price, tn.Due); err != nil {
			t.Fatalf("insert tender %s: %v", tn.ID, err)
		}
	}
	if _, err := NewIndexer(pool).Sync(t.Context()); err != nil {
		t.Fatalf("Sync: %v", err)
	}
}

func search(t *testing.T, s *Service, r Request) Response {
	t.Helper()
	r.Corpus = CorpusTenders
	resp, err := s.Search(t.Context(), r)
	if err != nil {
		t.Fatalf("Search(%+v): %v", r, err)
	}
	return resp
}

func docIDs(hits []Hit) []string {
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.DocID
	}
	slices.Sort(ids)
	return ids
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return n
}

func TestMigrationCreatesIndexedText(t *testing.T) {
	pool := freshDatabase(t)
	var volatility, unaccented string
	if err := pool.QueryRow(t.Context(),
		`SELECT provolatile::text, f_unaccent('Papelería ÁÉÍÓÚ ñ') FROM pg_proc WHERE proname = 'f_unaccent' LIMIT 1`,
	).Scan(&volatility, &unaccented); err != nil {
		t.Fatalf("read f_unaccent: %v", err)
	}
	if volatility != "i" || unaccented != "Papeleria AEIOU n" {
		t.Errorf("f_unaccent: volatility %q, result %q; want IMMUTABLE and %q", volatility, unaccented, "Papeleria AEIOU n")
	}
	if n := count(t, pool, `SELECT count(*) FROM pg_indexes
		WHERE tablename = 'indexed_text' AND indexdef LIKE '%USING gin (tsv)%'`); n != 1 {
		t.Errorf("GIN indexes on indexed_text.tsv = %d, want 1", n)
	}
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO indexed_text (text_id, body) VALUES ('\x01', 'suministro de papelería')`); err != nil {
		t.Fatalf("insert text: %v", err)
	}
	var tsv string
	if err := pool.QueryRow(t.Context(), `SELECT tsv::text FROM indexed_text LIMIT 1`).Scan(&tsv); err != nil {
		t.Fatalf("read tsv: %v", err)
	}
	if !strings.Contains(tsv, "'papeleri'") || strings.Contains(tsv, "'de'") {
		t.Errorf("tsv = %s, want unaccented Spanish stems without stop words", tsv)
	}
}

func TestSyncStoresEachTextOnce(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, map[string]string{"B1": "Antioquia"}, []seedTender{
		{ID: "T1", Buyer: "B1", Title: "Suministro de PAPELERÍA", Description: "Resmas carta"},
		{ID: "T2", Buyer: "B1", Title: "suministro  de papelería", Description: "resmas   carta"},
		{ID: "T3", Buyer: "B1", Title: "Obra civil"},
		{ID: "T4", Buyer: "B1"},
	})
	if n := count(t, pool, `SELECT count(*) FROM indexed_text`); n != 2 {
		t.Errorf("indexed_text rows = %d, want 2", n)
	}
	var body string
	if err := pool.QueryRow(t.Context(), `
		SELECT it.body FROM indexed_text it JOIN document_text d USING (text_id) WHERE d.doc_id = 'T1' LIMIT 1`,
	).Scan(&body); err != nil {
		t.Fatalf("read T1 text: %v", err)
	}
	if body != "suministro de papelería resmas carta" {
		t.Errorf("T1 body = %q, want title then description, normalized", body)
	}
	if n := count(t, pool, `SELECT count(DISTINCT text_id) FROM document_text WHERE doc_id IN ('T1', 'T2')`); n != 1 {
		t.Errorf("T1 and T2 link to %d texts, want 1", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM document_text WHERE doc_id = 'T4'`); n != 0 {
		t.Errorf("T4 has no text but was linked %d times", n)
	}
}

func TestSyncRewritesOnlyChangedTexts(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, map[string]string{"B1": "Antioquia"}, []seedTender{
		{ID: "T1", Buyer: "B1", Title: "Suministro de papelería"},
		{ID: "T2", Buyer: "B1", Title: "Obra civil"},
	})
	ix := NewIndexer(pool)
	if n, err := ix.Sync(t.Context()); err != nil || n != 0 {
		t.Errorf("second Sync = %d, %v; want 0, nil", n, err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE tender SET title = 'Obra civil vial' WHERE tender_id = 'T2'`); err != nil {
		t.Fatal(err)
	}
	if n, err := ix.Sync(t.Context()); err != nil || n != 1 {
		t.Errorf("Sync after a title change = %d, %v; want 1, nil", n, err)
	}
}

func TestSyncUnlinksTendersThatLostTheirText(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, departments, []seedTender{
		{ID: "P1", Buyer: "ANT", Title: "Suministro de papelería", Due: days(10)},
		{ID: "P2", Buyer: "ANT", Title: "Suministro de papelería escolar", Due: days(10)},
	})
	if _, err := pool.Exec(t.Context(), `UPDATE tender SET title = NULL, description = NULL WHERE tender_id = 'P1'`); err != nil {
		t.Fatal(err)
	}
	if n, err := NewIndexer(pool).Sync(t.Context()); err != nil || n != 1 {
		t.Errorf("Sync after emptying P1 = %d, %v; want 1 removed link, nil", n, err)
	}
	resp := search(t, NewService(pool, nil, platform.NewClock(&now)), Request{Query: "papelería"})
	if got := docIDs(resp.Hits); !slices.Equal(got, []string{"P2"}) {
		t.Errorf("hits %v, want [P2]: P1 no longer says papelería", got)
	}
}

func TestSyncSpansPages(t *testing.T) {
	pool := freshDatabase(t)
	const tenders = syncPage*2 + 7
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO tender (tender_id, title, row_hash)
		SELECT 'T' || lpad(i::text, 6, '0'), 'Proceso ' || (i % 10), '\x00' FROM generate_series(1, $1) i`,
		tenders); err != nil {
		t.Fatalf("insert tenders: %v", err)
	}
	n, err := NewIndexer(pool).Sync(t.Context())
	if err != nil || n != tenders {
		t.Fatalf("Sync = %d, %v; want %d, nil", n, err, tenders)
	}
	if got := count(t, pool, `SELECT count(*) FROM indexed_text`); got != 10 {
		t.Errorf("indexed_text rows = %d, want 10", got)
	}
}

// papeleria are the tenders behind FR-6: only P1 is open, from Antioquia and
// about stationery.
var papeleria = []seedTender{
	{ID: "P1", Buyer: "ANT", Title: "Suministro de papelería para la gobernación", Due: days(10)},
	{ID: "P2", Buyer: "ANT", Title: "Suministro de papelería y útiles", Due: days(-1)},
	{ID: "P3", Buyer: "CUN", Title: "Suministro de papelería escolar", Due: days(10)},
	{ID: "P4", Buyer: "ANT", Title: "Suministro de papelería de oficina"},
	{ID: "P5", Buyer: "ANT", Title: "Mantenimiento de aires acondicionados", Due: days(10)},
}

var departments = map[string]string{"ANT": "Antioquia", "CUN": "Cundinamarca"}

func TestSearchReturnsOnlyOpenTendersOfTheDepartment(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, departments, papeleria)
	s := NewService(pool, nil, platform.NewClock(&now))

	for _, department := range []string{"Antioquia", "ANTIOQUÍA"} {
		resp := search(t, s, Request{Query: "suministro de papelería", Filters: Filters{Department: department}})
		if got := docIDs(resp.Hits); !slices.Equal(got, []string{"P1"}) {
			t.Errorf("department %q: hits %v, want [P1]", department, got)
		}
		if resp.Variant != VariantFTS || resp.Degraded || resp.NextCursor != "" {
			t.Errorf("department %q: response %+v, want fts, not degraded, one page", department, resp)
		}
	}
	resp := search(t, s, Request{Query: "papeleria"})
	if got := docIDs(resp.Hits); !slices.Equal(got, []string{"P1", "P3"}) {
		t.Errorf("unaccented query without filters: hits %v, want [P1 P3]", got)
	}
}

func TestSearchComputesOpenAsOfTheSnapshot(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, departments, papeleria)
	t.Setenv("RADAR_DATABASE_URL", testDatabaseURL())
	t.Setenv("RADAR_DEPLOYMENT", "lab")

	cases := map[string][]string{
		// Before P2 closed, both Antioquia tenders were open.
		now.AddDate(0, 0, -2).Format(time.RFC3339): {"P1", "P2"},
		now.AddDate(0, 0, 11).Format(time.RFC3339): nil,
	}
	for snapshot, want := range cases {
		t.Setenv("RADAR_SNAPSHOT", snapshot)
		cfg, err := platform.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		s := NewService(pool, nil, platform.NewClock(cfg.Snapshot))
		resp := search(t, s, Request{Query: "papelería", Filters: Filters{Department: "Antioquia"}})
		if got := docIDs(resp.Hits); !slices.Equal(got, want) {
			t.Errorf("RADAR_SNAPSHOT=%s: hits %v, want %v", snapshot, got, want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestSearchFilters(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, departments, []seedTender{
		{ID: "F1", Buyer: "ANT", Title: "Compra de papel", Method: "Mínima cuantía", UNSPSC: "V1.14111500", Price: 5e6, Due: days(3)},
		{ID: "F2", Buyer: "ANT", Title: "Compra de papel", Method: "Licitación pública", UNSPSC: "V1.44121600", Price: 9e8, Due: days(30)},
	})
	s := NewService(pool, nil, platform.NewClock(&now))
	cases := map[string]struct {
		f    Filters
		want []string
	}{
		"none":         {Filters{}, []string{"F1", "F2"}},
		"method":       {Filters{Method: "Licitación pública"}, []string{"F2"}},
		"unspsc":       {Filters{UNSPSC: "V1.14111500"}, []string{"F1"}},
		"value min":    {Filters{ValueMin: ptr(1e8)}, []string{"F2"}},
		"value max":    {Filters{ValueMax: ptr(1e7)}, []string{"F1"}},
		"value range":  {Filters{ValueMin: ptr(1e6), ValueMax: ptr(1e9)}, []string{"F1", "F2"}},
		"due before":   {Filters{DueBefore: days(7)}, []string{"F1"}},
		"no such dept": {Filters{Department: "Vaupés"}, nil},
	}
	for name, c := range cases {
		got := docIDs(search(t, s, Request{Query: "papel", Filters: c.f}).Hits)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: hits %v, want %v", name, got, c.want)
		}
	}
}

func TestSearchGroupsTendersThatShareText(t *testing.T) {
	pool := freshDatabase(t)
	seed(t, pool, departments, []seedTender{
		{ID: "G1", Buyer: "ANT", Title: "Suministro de papelería", Due: days(5)},
		{ID: "G2", Buyer: "CUN", Title: "Suministro de papelería", Due: days(5)},
		{ID: "G3", Buyer: "ANT", Title: "Suministro de papelería, tóner y cartuchos de tinta", Due: days(5)},
		{ID: "G4", Buyer: "CUN", Title: "SUMINISTRO DE PAPELERÍA", Due: days(5)},
	})
	resp := search(t, NewService(pool, nil, platform.NewClock(&now)), Request{Query: "papelería"})
	if len(resp.Hits) != 4 {
		t.Fatalf("hits = %+v, want 4", resp.Hits)
	}
	shared := hex.EncodeToString(TextID("suministro de papelería"))
	var sharing []Hit
	for i, h := range resp.Hits {
		if h.TextID != shared {
			continue
		}
		if len(sharing) > 0 && resp.Hits[i-1].TextID != shared {
			t.Errorf("hits sharing a text are not next to each other: %+v", resp.Hits)
		}
		sharing = append(sharing, h)
	}
	if got := docIDs(sharing); !slices.Equal(got, []string{"G1", "G2", "G4"}) {
		t.Fatalf("hits with the shared text: %v, want [G1 G2 G4]", got)
	}
	for _, h := range sharing[1:] {
		if h.Score != sharing[0].Score || h.Ranks["fts"] != sharing[0].Ranks["fts"] {
			t.Errorf("hit %s: score %v rank %v; the text's other hits have %v and %v",
				h.DocID, h.Score, h.Ranks, sharing[0].Score, sharing[0].Ranks)
		}
	}
}

func TestSearchPagesWithCursor(t *testing.T) {
	pool := freshDatabase(t)
	tenders := make([]seedTender, 5)
	for i := range tenders {
		tenders[i] = seedTender{ID: "C" + string(rune('1'+i)), Buyer: "ANT", Title: "Compra de papel", Due: days(5)}
	}
	seed(t, pool, departments, tenders)
	s := NewService(pool, nil, platform.NewClock(&now))

	var seen []string
	cursor := ""
	for page := 0; page < 10; page++ {
		resp := search(t, s, Request{Query: "papel", Limit: 2, Cursor: cursor})
		for _, h := range resp.Hits {
			seen = append(seen, h.DocID)
		}
		if cursor = resp.NextCursor; cursor == "" {
			break
		}
	}
	slices.Sort(seen)
	if !slices.Equal(seen, []string{"C1", "C2", "C3", "C4", "C5"}) {
		t.Errorf("pages returned %v, want each of C1..C5 once", seen)
	}
}

func TestInjectionPayloadsAreLiterals(t *testing.T) {
	pool := freshDatabase(t)
	const payload = "'; DROP TABLE tender; --"
	seed(t, pool, departments, []seedTender{
		{ID: "I1", Buyer: "ANT", Title: "Compra de papel " + payload, Due: days(5)},
		{ID: "I2", Buyer: "ANT", Title: "Compra de papel", Due: days(5)},
	})
	s := NewService(pool, nil, platform.NewClock(&now))

	requests := []Request{
		{Query: payload},
		{Query: "papel", Filters: Filters{Department: payload}},
		{Query: "papel", Filters: Filters{Method: payload, UNSPSC: payload}},
		{Query: `papel" OR "1"="1`},
		{Query: "papel) | !(x & y:*"},
		// AB-2: a 10.000-character query, as many words and as one word longer
		// than PostgreSQL indexes.
		{Query: strings.Repeat("papel ", 1700)},
		{Query: strings.Repeat("a", 10000)},
	}
	for _, r := range requests {
		search(t, s, r)
	}
	if n := count(t, pool, `SELECT count(*) FROM tender`); n != 2 {
		t.Fatalf("tender rows = %d after the payloads, want 2", n)
	}
	if got := docIDs(search(t, s, Request{Query: payload}).Hits); !slices.Equal(got, []string{"I1"}) {
		t.Errorf("payload as a query found %v, want the tender whose title contains it, [I1]", got)
	}
}
