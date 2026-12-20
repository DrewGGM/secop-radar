//go:build integration

package ingest

import (
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/catalog"
	"secop-radar/internal/platform"
	"secop-radar/internal/socrata"
)

func textsDeps(pool *pgxpool.Pool, client *socrata.Client, rawDir string) Deps {
	d := Deps{Socrata: client, Catalog: catalog.NewStore(pool), RawDir: rawDir}
	d.Config.Datasets = map[string]string{"contracts": "jbjy-vk9h"}
	return d
}

// contractBodies maps each linked contract to its indexed text.
func contractBodies(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT d.doc_id, t.body FROM document_text d JOIN indexed_text t USING (text_id)
WHERE d.doc_kind = 'contract' LIMIT 100`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, body string
		if err := rows.Scan(&id, &body); err != nil {
			t.Fatal(err)
		}
		out[id] = body
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// assertTextsRun checks the ingest_run row of rep; a nil watermark means
// only that one was recorded.
func assertTextsRun(t *testing.T, pool *pgxpool.Pool, rep TextsReport, status string, seen int, watermark *time.Time) {
	t.Helper()
	var gotStatus string
	var gotSeen int
	var gotMark *time.Time
	err := pool.QueryRow(t.Context(), `SELECT status, rows_seen, watermark FROM ingest_run WHERE run_id = $1 AND dataset = 'contract_texts'`,
		rep.RunID).Scan(&gotStatus, &gotSeen, &gotMark)
	if err != nil {
		t.Fatalf("ingest_run of %s: %v", rep.RunID, err)
	}
	if gotStatus != status || gotSeen != seen || gotMark == nil || (watermark != nil && !gotMark.Equal(*watermark)) {
		t.Errorf("ingest_run = %s, %d rows, watermark %v; want %s, %d, %v", gotStatus, gotSeen, gotMark, status, seen, watermark)
	}
}

func TestContractTextsLoadsTheIndexWithoutRawFiles(t *testing.T) {
	pool := freshDatabase(t)
	src := &scriptedSource{pages: [][]map[string]any{
		{contract("CO1.PCCNTR.1", "2016-01-29T12:06:39.139", "Apoyo a la gestión de C.C. "+contractDoc, ""),
			contract("CO1.PCCNTR.2", "2024-03-01T10:00:00.000", "Obra civil", "Obra civil")},
		{contract("CO1.PCCNTR.3", "", "Suministro de papelería", "Útiles de oficina"), contract("CO1.PCCNTR.4", "", "", "")},
	}}
	rawDir := t.TempDir()
	rep, err := RunContractTexts(t.Context(), textsDeps(pool, src.start(t), rawDir), platform.NewClock(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"CO1.PCCNTR.1": "apoyo a la gestión de c.c. [doc]",
		"CO1.PCCNTR.2": "obra civil",
		"CO1.PCCNTR.3": "suministro de papelería útiles de oficina",
	}
	if got := contractBodies(t, pool); !maps.Equal(got, want) {
		t.Errorf("linked contracts = %q, want %q", got, want)
	}
	if entries, err := os.ReadDir(rawDir); err != nil || len(entries) != 0 {
		t.Errorf("raw dir holds %d entries (%v), want none", len(entries), err)
	}
	wantMark := time.Date(2024, 3, 1, 15, 0, 0, 0, time.UTC)
	assertTextsRun(t, pool, rep, statusSucceeded, 4, &wantMark)
	if rep.LinksWritten != 3 || rep.Pages != 2 || rep.MaxPageRows != 2 || rep.ObjectEmpty != 1 || rep.ObjectWords.P99 != 7 {
		t.Errorf("report = %+v", rep)
	}
}

func TestContractTextsRunTwiceWritesNothing(t *testing.T) {
	pool := freshDatabase(t)
	page := []map[string]any{contract("CO1.PCCNTR.9", "", "Transporte escolar", "")}
	for i, wantLinks := range []int{1, 0} {
		src := &scriptedSource{pages: [][]map[string]any{{}, page}}
		rep, err := RunContractTexts(t.Context(), textsDeps(pool, src.start(t), ""), platform.NewClock(nil))
		if err != nil || rep.LinksWritten != wantLinks {
			t.Errorf("run %d: %d links written (%v), want %d", i+1, rep.LinksWritten, err, wantLinks)
		}
	}
	emptied := &scriptedSource{pages: [][]map[string]any{{}, {contract("CO1.PCCNTR.9", "", "", "")}}}
	if rep, err := RunContractTexts(t.Context(), textsDeps(pool, emptied.start(t), ""), platform.NewClock(nil)); err != nil || rep.LinksWritten != 1 {
		t.Errorf("emptied text: %d links written (%v), want the link removed", rep.LinksWritten, err)
	}
	if got := contractBodies(t, pool); len(got) != 0 {
		t.Errorf("contracts still linked: %v", got)
	}
}

// TestContractTextsResumesFromAFailedRun fails in the undated phase, after the
// dated rows were loaded: their newest date is where the next run starts.
func TestContractTextsResumesFromAFailedRun(t *testing.T) {
	pool := freshDatabase(t)
	at := "2025-07-01T08:00:00.500"
	failing := &scriptedSource{pages: [][]map[string]any{{contract("CO1.PCCNTR.5", at, "Aseo", "")}}, failAt: 2}
	rep, err := RunContractTexts(t.Context(), textsDeps(pool, failing.start(t), ""), platform.NewClock(nil))
	if err == nil || rep.Status != statusFailed || !strings.Contains(rep.FailureReason, "status 400") {
		t.Fatalf("run = %+v, %v; want failed on the undated page", rep, err)
	}
	assertTextsRun(t, pool, rep, statusFailed, 1, nil)
	next := &scriptedSource{}
	rep, err = RunContractTexts(t.Context(), textsDeps(pool, next.start(t), ""), platform.NewClock(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := next.wheres()[0], "ultima_actualizacion >= '"+at+"'"; got != want {
		t.Errorf("resumed with %q, want %q", got, want)
	}
	assertTextsRun(t, pool, rep, statusSucceeded, 0, rep.Since)
}

func TestContractTextsRefusesWhileContractsAreLocked(t *testing.T) {
	pool := freshDatabase(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var locked bool
	if err := conn.QueryRow(t.Context(), tryLockSQL, "contracts").Scan(&locked); err != nil || !locked {
		t.Fatalf("take lock: %v %v", locked, err)
	}
	src := &scriptedSource{}
	if _, err := RunContractTexts(t.Context(), textsDeps(pool, src.start(t), ""), platform.NewClock(nil)); err == nil {
		t.Error("RunContractTexts ran while the contracts lock was held")
	}
	if n := count(t, pool, "ingest_run"); n != 0 || len(src.queries) != 0 {
		t.Errorf("a refused run wrote %d ingest_run rows and made %d calls", n, len(src.queries))
	}
}
