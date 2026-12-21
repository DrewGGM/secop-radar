//go:build integration

package ingest

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// contractTables is a fingerprint of what a contracts run leaves.
func contractTables(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	return slices.Concat(
		column(t, pool, `SELECT contract_id || '|' || coalesce(portfolio_id, '') || '|' || coalesce(supplier_id, '') || '|' ||
			coalesce(rep_id, '') || '|' || coalesce(value::text, '') || '|' || coalesce(signed_at::text, '') FROM contract ORDER BY 1`),
		column(t, pool, `SELECT supplier_id || '|' || kind || '|' || doc_key || '|' || coalesce(name, '') FROM supplier ORDER BY 1`),
		column(t, pool, `SELECT rep_id || '|' || coalesce(name, '') FROM legal_rep ORDER BY 1`),
		column(t, pool, `SELECT supplier_id || '|' || rep_id || '|' || first_seen || '|' || last_seen || '|' || contracts FROM supplier_rep ORDER BY 1`),
	)
}

func assertContractsLoaded(t *testing.T, pool *pgxpool.Pool, tables []string) {
	t.Helper()
	if !slices.ContainsFunc(tables, func(s string) bool { return strings.Contains(s, "|12500000|2026-11-18") }) {
		t.Errorf("no contract kept its value and signing date: %v", tables)
	}
	if pairs := column(t, pool, `SELECT contracts::text FROM supplier_rep`); !slices.Equal(pairs, []string{"1"}) {
		t.Errorf("supplier_rep contracts = %v, want one pair with one contract", pairs)
	}
}

func TestRunContractsIsIdempotentAndRebuildsFromRaw(t *testing.T) {
	page := loadSentinel(t)
	pool := freshDatabase(t)
	rawDir := t.TempDir()
	src := &fakeSource{rows: page.ContractRows}
	d := deps(pool, src.start(t), rawDir)
	rep, err := Run(t.Context(), d, Options{Dataset: DatasetContracts, Since: since})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.RowsChanged != 3 || rep.OrphanContracts != 3 {
		t.Errorf("report = %+v, want 3 contracts written, all without a known process", rep)
	}
	if got := column(t, pool, `SELECT orphan_contracts::text FROM ingest_run`); !slices.Equal(got, []string{"3"}) {
		t.Errorf("ingest_run.orphan_contracts = %v, want 3", got)
	}
	first := contractTables(t, pool)
	assertContractsLoaded(t, pool, first)
	again, err := Run(t.Context(), d, Options{Dataset: DatasetContracts, Since: since})
	if err != nil || again.RowsChanged != 0 {
		t.Fatalf("second Run = %+v, %v; want nothing changed", again, err)
	}
	if got := contractTables(t, pool); !slices.Equal(got, first) {
		t.Errorf("a second run changed the tables:\n got  %v\n want %v", got, first)
	}

	rebuilt := freshDatabase(t)
	runDir := filepath.Join(rawDir, "contracts", rep.RunID.String())
	if _, err := Run(t.Context(), deps(rebuilt, nil, ""), Options{Dataset: DatasetContracts, FromRaw: runDir}); err != nil {
		t.Fatalf("from-raw Run: %v", err)
	}
	if got := contractTables(t, rebuilt); !slices.Equal(got, first) {
		t.Errorf("the rebuild from raw files differs:\n got  %v\n want %v", got, first)
	}
}
