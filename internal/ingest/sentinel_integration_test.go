//go:build integration

package ingest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/catalog"
	"secop-radar/internal/search"
)

type sentinelPage struct {
	Document     string           `json:"sentinel_document"`
	Name         string           `json:"sentinel_name"`
	RepDocument  string           `json:"sentinel_rep_document"`
	Rows         []map[string]any `json:"rows"`
	ContractRows []map[string]any `json:"contract_rows"`
}

func loadSentinel(t *testing.T) sentinelPage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "sentinel_page.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p sentinelPage
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

// captureLogs sends the default logger to a buffer for the rest of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// TestSentinel is the fitness test of ADR-0004: a page that awards a tender
// to a natural person, whose document also appears in the free text, leaves
// neither the document nor the name in any text column of the database, in
// the raw files or in the logs.
func TestSentinel(t *testing.T) {
	page := loadSentinel(t)
	logs := captureLogs(t)
	pool := freshDatabase(t)
	rawDir := t.TempDir()
	src := &fakeSource{rows: page.Rows}
	if _, err := Run(t.Context(), deps(pool, src.start(t), rawDir), Options{Dataset: DatasetTenders, Since: since}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := search.NewIndexer(pool).Sync(t.Context()); err != nil {
		t.Fatalf("index: %v", err)
	}
	if n := count(t, pool, "supplier"); n != 2 {
		t.Fatalf("suppliers = %d, want the two awarded ones", n)
	}
	assertNoSentinel(t, pool, rawDir, logs, page.Document, "1.012.345.678", page.Name)
}

// TestSentinelContracts is TestSentinel for contracts: the natural person
// signs a contract, appears as its representative and, with no keyword
// before the number, in its object; a legal person's representative has
// another document. Neither document nor the natural name is stored, logged
// or written to a raw file.
func TestSentinelContracts(t *testing.T) {
	page := loadSentinel(t)
	logs := captureLogs(t)
	pool := freshDatabase(t)
	rawDir := t.TempDir()
	d := deps(pool, (&fakeSource{rows: page.Rows}).start(t), rawDir)
	if _, err := Run(t.Context(), d, Options{Dataset: DatasetTenders, Since: since}); err != nil {
		t.Fatalf("tenders Run: %v", err)
	}
	d.Socrata = (&fakeSource{rows: page.ContractRows}).start(t)
	rep, err := Run(t.Context(), d, Options{Dataset: DatasetContracts, Since: since})
	if err != nil {
		t.Fatalf("contracts Run: %v", err)
	}
	if rep.RowsSeen != 3 || rep.OrphanContracts != 2 {
		t.Errorf("report = %+v, want 3 contracts, 2 of them without a known process", rep)
	}
	if n := count(t, pool, "legal_rep"); n != 1 {
		t.Errorf("legal representatives = %d, want only the legal person's real one", n)
	}
	assertNoSentinel(t, pool, rawDir, logs, page.Document, "1.012.345.678", page.Name, page.RepDocument, "1.098.000.111")
}

// assertNoSentinel looks for each needle in every text column, every raw file
// under rawDir and the captured logs.
func assertNoSentinel(t *testing.T, pool *pgxpool.Pool, rawDir string, logs *bytes.Buffer, needles ...string) {
	t.Helper()
	for _, needle := range needles {
		for _, hit := range textColumnHits(t, pool, needle) {
			t.Errorf("%q reached the database column %s", needle, hit)
		}
		if f := rawFileWith(t, rawDir, needle); f != "" {
			t.Errorf("%q reached the raw file %s", needle, f)
		}
		if strings.Contains(strings.ToLower(logs.String()), strings.ToLower(needle)) {
			t.Errorf("%q reached the logs", needle)
		}
	}
	if logs.Len() == 0 {
		t.Error("no log output was captured, so the log check proves nothing")
	}
}

// textColumnHits lists the columns of every table of the schema, read as
// text, whose value contains needle in any case.
func textColumnHits(t *testing.T, pool *pgxpool.Pool, needle string) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND data_type IN ('text', 'character varying', 'character', 'jsonb', 'json', 'tsvector', 'ARRAY')`)
	if err != nil {
		t.Fatal(err)
	}
	cols, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]string, error) {
		var c [2]string
		return c, r.Scan(&c[0], &c[1])
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) < 10 {
		t.Fatalf("found %d text columns; the schema query is wrong", len(cols))
	}
	var hits []string
	for _, c := range cols {
		q := "SELECT count(*) FROM " + pgx.Identifier{c[0]}.Sanitize() +
			" WHERE " + pgx.Identifier{c[1]}.Sanitize() + "::text ILIKE '%' || $1 || '%'"
		var n int
		if err := pool.QueryRow(t.Context(), q, needle).Scan(&n); err != nil {
			t.Fatalf("search %s.%s: %v", c[0], c[1], err)
		}
		if n > 0 {
			hits = append(hits, c[0]+"."+c[1])
		}
	}
	return hits
}

// rawFileWith returns the first raw file under dir whose decompressed content
// contains needle in any case.
func rawFileWith(t *testing.T, dir, needle string) string {
	t.Helper()
	var found string
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || found != "" {
			return err
		}
		f, err := os.Open(path) //nolint:gosec // a path under t.TempDir
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(gz)
		if err != nil {
			return err
		}
		if bytes.Contains(bytes.ToLower(b), bytes.ToLower([]byte(needle))) {
			found = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

type storedSupplier struct {
	ID, Kind, DocKey string
	Name             *string
}

func suppliers(t *testing.T, pool *pgxpool.Pool) map[string]storedSupplier {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT supplier_id, kind, doc_key, name FROM supplier`)
	if err != nil {
		t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[storedSupplier])
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]storedSupplier, len(all))
	for _, s := range all {
		out[s.ID] = s
	}
	return out
}

func awardedLinks(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, l := range column(t, pool, `SELECT tender_id || '=' || coalesce(awarded_supplier_id, '') FROM tender`) {
		id, sp, _ := strings.Cut(l, "=")
		out[id] = sp
	}
	return out
}

// assertAwarded compares the supplier table and the awarded links of pool
// with what the sentinel page must leave.
func assertAwarded(t *testing.T, pool *pgxpool.Pool, page sentinelPage) {
	t.Helper()
	want := map[string]storedSupplier{
		"700000101": {"700000101", "natural", Pseudonymize(testKey, labelNatural, naturalDocType, page.Document), nil},
		"700000102": {"700000102", "legal", "900123456", ptrTo("PAPELERIA DE PRUEBA SAS")},
	}
	if got := suppliers(t, pool); !jsonEqual(t, got, want) {
		t.Errorf("suppliers = %+v, want %+v", got, want)
	}
	wantLinks := map[string]string{"CO1.REQ.900001": "700000101", "CO1.REQ.900002": "700000102", "CO1.REQ.900003": ""}
	if links := awardedLinks(t, pool); !jsonEqual(t, links, wantLinks) {
		t.Errorf("awarded links = %v, want %v", links, wantLinks)
	}
}

func TestRunStoresAwardedSuppliers(t *testing.T) {
	page := loadSentinel(t)
	pool := freshDatabase(t)
	rawDir := t.TempDir()
	src := &fakeSource{rows: page.Rows}
	d := deps(pool, src.start(t), rawDir)
	rep, err := Run(t.Context(), d, Options{Dataset: DatasetTenders, Since: since})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	assertAwarded(t, pool, page)
	again, err := Run(t.Context(), d, Options{Dataset: DatasetTenders, Since: since})
	if err != nil || again.RowsChanged != 0 {
		t.Fatalf("second Run = %+v, %v; want nothing changed", again, err)
	}

	// A rebuild from the raw files needs no key and gives the same rows.
	rebuilt := freshDatabase(t)
	runDir := filepath.Join(rawDir, "tenders", rep.RunID.String())
	if _, err := Run(t.Context(), deps(rebuilt, src.start(t), t.TempDir()), Options{Dataset: DatasetTenders, FromRaw: runDir}); err != nil {
		t.Fatalf("from-raw Run: %v", err)
	}
	assertAwarded(t, rebuilt, page)
}

// TestAwardedSupplierBelongsToItsVersion reloads the sentinel tenders from
// raw files without supplier columns, as a raw file written before T-013
// has them: at the stored version the winner stays (Q-41); a newer version
// that names no winner drops it.
func TestAwardedSupplierBelongsToItsVersion(t *testing.T) {
	page := loadSentinel(t)
	pool := freshDatabase(t)
	d := deps(pool, (&fakeSource{rows: page.Rows}).start(t), t.TempDir())
	if _, err := Run(t.Context(), d, Options{Dataset: DatasetTenders, Since: since}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	reload := func(at string) {
		t.Helper()
		rows := transform(DatasetTenders, page.Rows)
		for _, r := range rows {
			delete(r, "nit_del_proveedor_adjudicado")
			delete(r, "nombre_del_proveedor")
			if at != "" {
				r["fecha_de_ultima_publicaci"] = at
			}
		}
		dir := t.TempDir()
		if err := writeRawPage(dir, 0, rows); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(t.Context(), d, Options{Dataset: DatasetTenders, FromRaw: dir}); err != nil {
			t.Fatalf("from-raw Run: %v", err)
		}
	}
	reload("")
	assertAwarded(t, pool, page)
	reload("2026-11-20T08:00:00")
	if links := awardedLinks(t, pool); links["CO1.REQ.900001"] != "" || links["CO1.REQ.900002"] != "" {
		t.Errorf("awarded links = %v; a new version without a winner keeps none", links)
	}
}

func TestUpsertSuppliersMergesTowardNatural(t *testing.T) {
	pool := freshDatabase(t)
	st := catalog.NewStore(pool)
	pseud := strings.Repeat("ab", 32)
	legal := catalog.Supplier{SupplierID: "S1", Kind: catalog.KindLegal, DocKey: "900123456", Name: ptrTo("OBRAS SAS"), IsSME: ptrTo(true)}
	steps := []struct {
		name string
		in   []catalog.Supplier
		want storedSupplier
		st   catalog.UpsertStats
	}{
		{"insert", []catalog.Supplier{legal}, storedSupplier{"S1", "legal", "900123456", ptrTo("OBRAS SAS")}, catalog.UpsertStats{Inserted: 1}},
		{"same again", []catalog.Supplier{legal}, storedSupplier{"S1", "legal", "900123456", ptrTo("OBRAS SAS")}, catalog.UpsertStats{Unchanged: 1}},
		{"missing name keeps the known one", []catalog.Supplier{{SupplierID: "S1", Kind: catalog.KindLegal, DocKey: "800123456"}},
			storedSupplier{"S1", "legal", "800123456", ptrTo("OBRAS SAS")}, catalog.UpsertStats{Updated: 1}},
		{"natural wins and drops the name", []catalog.Supplier{{SupplierID: "S1", Kind: catalog.KindNatural, DocKey: pseud}},
			storedSupplier{"S1", "natural", pseud, nil}, catalog.UpsertStats{Updated: 1}},
		{"legal cannot bring the NIT or the name back", []catalog.Supplier{legal}, storedSupplier{"S1", "natural", pseud, nil}, catalog.UpsertStats{Unchanged: 1}},
	}
	for _, s := range steps {
		stats, err := st.UpsertSuppliers(t.Context(), s.in)
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if got := suppliers(t, pool)["S1"]; !jsonEqual(t, got, s.want) || stats != s.st {
			t.Errorf("%s: stored %+v with %+v, want %+v with %+v", s.name, got, stats, s.want, s.st)
		}
	}
	// The same rule inside one batch, and an insert that names a natural
	// person keeps no name.
	batch := []catalog.Supplier{
		{SupplierID: "S2", Kind: catalog.KindLegal, DocKey: "900000001", Name: ptrTo("A SAS")},
		{SupplierID: "S2", Kind: catalog.KindNatural, DocKey: pseud},
		{SupplierID: "S2", Kind: catalog.KindLegal, DocKey: "900000002", Name: ptrTo("B SAS")},
		{SupplierID: "S3", Kind: catalog.KindNatural, DocKey: pseud, Name: ptrTo("PERSONA")},
		{SupplierID: "", Kind: catalog.KindLegal, DocKey: "900000003"},
	}
	stats, err := st.UpsertSuppliers(t.Context(), batch)
	if err != nil {
		t.Fatal(err)
	}
	got := suppliers(t, pool)
	if stats.Inserted != 2 || !jsonEqual(t, got["S2"], storedSupplier{"S2", "natural", pseud, nil}) || got["S3"].Name != nil {
		t.Errorf("batch stored %+v and %+v with %+v", got["S2"], got["S3"], stats)
	}
}

// TestSupplierTableRefusesExposure is the second line of ADR-0004: whatever
// the code above does, the schema itself rejects a named natural person and a
// document in clear for one.
func TestSupplierTableRefusesExposure(t *testing.T) {
	pool := freshDatabase(t)
	for _, q := range []string{
		`INSERT INTO supplier (supplier_id, kind, doc_key, name) VALUES ('N1', 'natural', repeat('ab', 32), 'PERSONA')`,
		`INSERT INTO supplier (supplier_id, kind, doc_key) VALUES ('N2', 'natural', '1012345678')`,
		`INSERT INTO supplier (supplier_id, kind, doc_key) VALUES ('L1', 'legal', '1012345678')`,
		`INSERT INTO supplier (supplier_id, kind, doc_key) VALUES ('X1', 'other', '900123456')`,
	} {
		if _, err := pool.Exec(t.Context(), q); err == nil {
			t.Errorf("the schema accepted: %s", q)
		}
	}
}
