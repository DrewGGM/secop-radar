//go:build integration

package catalog

import (
	"context"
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
		pool.Close()
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	if err := platform.Migrate(t.Context(), pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return pool
}

// forbiddenColumns is a literal copy of the column names of
// docs/data-sources.md §3, which never reach the database under their own
// name, and forbiddenParts the words of the ones it groups ("sus tipos y
// números de documento"). buyer.nit is the NIT of a public entity
// (architecture.md §6), not the supplier column of the same name.
var (
	forbiddenColumns = []string{
		"nombre_del_banco", "tipo_de_cuenta", "n_mero_de_cuenta", "domicilio_representante_legal",
		"g_nero_representante_legal", "nacionalidad_representante_legal",
		"tipo_de_identificaci_n_representante_legal", "nombre_ordenador_del_gasto", "nombre_supervisor",
		"nombre_ordenador_de_pago", "identificaci_n_representante_legal", "documento_proveedor", "telefono",
		"fax", "correo", "direccion", "sitio_web", "ubicacion", "telefono_representante_legal",
		"correo_representante_legal", "n_mero_doc_representante_legal", "nit", "nit_del_proveedor_adjudicado",
		"nit_proveedor",
	}
	forbiddenParts = []string{"banco", "cuenta", "ordenador", "supervisor", "representante", "domicilio", "telefono", "correo"}
	allowedColumns = map[string]bool{"buyer.nit": true}
)

// privacyViolations are the invariants of ADR-0004 over the stored rows, each
// a count that must be zero.
var privacyViolations = map[string]string{
	"natural supplier with a name":         `SELECT count(*) FROM supplier WHERE kind = 'natural' AND name IS NOT NULL`,
	"natural doc_key that is not a HMAC":   `SELECT count(*) FROM supplier WHERE kind = 'natural' AND doc_key !~ '^[0-9a-f]{64}$'`,
	"representative of a natural supplier": `SELECT count(*) FROM supplier_rep r JOIN supplier s USING (supplier_id) WHERE s.kind = 'natural'`,
	"natural supplier's contract with a representative": `SELECT count(*) FROM contract c JOIN supplier s USING (supplier_id)
		WHERE s.kind = 'natural' AND c.rep_id IS NOT NULL`,
	"representative of no supplier": `SELECT count(*) FROM legal_rep r WHERE NOT EXISTS (SELECT 1 FROM supplier_rep x WHERE x.rep_id = r.rep_id)`,
}

// forbidden says why the column table.column must not exist, or "".
func forbidden(c string) string {
	_, col, _ := strings.Cut(c, ".")
	switch {
	case allowedColumns[c]:
		return ""
	case slices.Contains(forbiddenColumns, col):
		return "has the name of a forbidden source column"
	case slices.ContainsFunc(forbiddenParts, func(p string) bool { return strings.Contains(col, p) }):
		return "looks like a forbidden source column"
	}
	return ""
}

func hexKey(c byte) string { return strings.Repeat(string(c), 64) }

// loadPrivacyCases writes, through the Store, a legal supplier with its
// representative, a natural one that arrives with a name and a
// representative, and a legal one that a later source calls natural.
func loadPrivacyCases(t *testing.T, st *Store) {
	t.Helper()
	ctx := t.Context()
	name := "PERSONA NATURAL"
	signed := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	if _, err := st.UpsertSuppliers(ctx, []Supplier{
		{SupplierID: "S-LEGAL", Kind: KindLegal, DocKey: "900123456", Name: ptr("OBRAS SAS")},
		{SupplierID: "S-NATURAL", Kind: KindNatural, DocKey: hexKey('a'), Name: &name},
		{SupplierID: "S-TURNS", Kind: KindLegal, DocKey: "800123456", Name: ptr("SUMINISTROS LTDA")},
	}); err != nil {
		t.Fatal(err)
	}
	contracts := []Contract{
		{ContractID: "C-1", SupplierID: "S-LEGAL", RepID: hexKey('1'), SignedAt: &signed},
		{ContractID: "C-2", SupplierID: "S-NATURAL", RepID: hexKey('2'), SignedAt: &signed},
		{ContractID: "C-3", SupplierID: "S-TURNS", RepID: hexKey('3'), SignedAt: &signed},
	}
	if _, err := st.UpsertContracts(ctx, contracts); err != nil {
		t.Fatal(err)
	}
	reps := []LegalRep{{hexKey('1'), "REPRESENTANTE UNO"}, {hexKey('2'), name}, {hexKey('3'), "REPRESENTANTE TRES"}}
	var links []SupplierRep
	for _, c := range contracts {
		links = append(links, SupplierRep{SupplierID: c.SupplierID, RepID: c.RepID, SeenAt: signed})
	}
	if err := st.UpsertLegalReps(ctx, reps, links); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertSuppliers(ctx, []Supplier{{SupplierID: "S-TURNS", Kind: KindNatural, DocKey: hexKey('b')}}); err != nil {
		t.Fatal(err)
	}
}

func ptr(s string) *string { return &s }

func queryInt(t *testing.T, pool *pgxpool.Pool, q string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// TestPrivacyInvariants is the fitness test of ADR-0004 for the stored rows:
// no column carries a name of the forbidden list, and no natural supplier
// keeps a name, a document in clear or a representative.
func TestPrivacyInvariants(t *testing.T) {
	pool := freshDatabase(t)
	loadPrivacyCases(t, NewStore(pool))

	rows, err := pool.Query(t.Context(), `SELECT table_name || '.' || column_name FROM information_schema.columns WHERE table_schema = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		if reason := forbidden(c); reason != "" {
			t.Errorf("column %s %s", c, reason)
		}
	}
	for what, q := range privacyViolations {
		if n := queryInt(t, pool, q); n != 0 {
			t.Errorf("%s: %d rows", what, n)
		}
	}
	// The invariants hold over real rows, not over empty tables.
	if n := queryInt(t, pool, `SELECT count(*) FROM supplier_rep WHERE supplier_id = 'S-LEGAL' AND contracts = 1`); n != 1 {
		t.Errorf("the legal supplier has %d representative links with its contract, want 1", n)
	}
	if n := queryInt(t, pool, `SELECT count(*) FROM legal_rep`); n != 1 {
		t.Errorf("legal representatives = %d, want only the legal supplier's", n)
	}
	if n := queryInt(t, pool, `SELECT count(*) FROM contract WHERE rep_id IS NOT NULL`); n != 1 {
		t.Errorf("contracts with a representative = %d, want only the legal supplier's", n)
	}
}

func TestLegalRepTablesRefuseDocumentsInClear(t *testing.T) {
	pool := freshDatabase(t)
	for _, q := range []string{
		`INSERT INTO legal_rep (rep_id, name) VALUES ('79555444', 'X')`,
		`INSERT INTO contract (contract_id, rep_id, row_hash) VALUES ('C', '79555444', '\x00')`,
	} {
		if _, err := pool.Exec(t.Context(), q); err == nil {
			t.Errorf("%s was accepted", q)
		}
	}
}
