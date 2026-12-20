package ingest

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"secop-radar/internal/socrata"
)

// contractDoc is a made-up document number written into a contract object.
const contractDoc = "79.123.456"

// scriptedSource answers the n-th request with pages[n], an empty page once
// the script runs out, and HTTP 400 on call failAt (1-based; 0 never). It
// records every query.
type scriptedSource struct {
	mu      sync.Mutex
	pages   [][]map[string]any
	failAt  int
	queries []url.Values
}

func (s *scriptedSource) start(t *testing.T) *socrata.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.queries = append(s.queries, r.URL.Query())
		n := len(s.queries)
		if n == s.failAt {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		page := []map[string]any{}
		if n <= len(s.pages) {
			page = s.pages[n-1]
		}
		if err := json.NewEncoder(w).Encode(page); err != nil {
			t.Errorf("encode page: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	return socrata.New(socrata.Options{BaseURL: srv.URL})
}

func (s *scriptedSource) wheres() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, q := range s.queries {
		out = append(out, q.Get("$where"))
	}
	return out
}

// contract is a source row; an empty at leaves ultima_actualizacion out, as
// the API does for a null value.
func contract(id, at, object, description string) map[string]any {
	row := map[string]any{"id_contrato": id, "objeto_del_contrato": object, "descripcion_del_proceso": description}
	if at != "" {
		row["ultima_actualizacion"] = at
	}
	return row
}

// collect reads every page and returns the ids of the rows it yielded.
func collect(t *testing.T, client *socrata.Client, since *time.Time, size int) ([]string, error) {
	t.Helper()
	var ids []string
	for p, err := range contractTextPages(t.Context(), client, "jbjy-vk9h", since, size) {
		if err != nil {
			return ids, err
		}
		for _, r := range p.rows {
			ids = append(ids, r.id)
		}
	}
	return ids, nil
}

func TestContractTextsColumnsAreAllowlisted(t *testing.T) {
	allowed := Allowlist(DatasetContracts)
	for _, c := range contractTextColumns {
		if !slices.Contains(allowed, c) {
			t.Errorf("column %s is not in the contracts allowlist", c)
		}
	}
}

func TestContractTextsAsksOnlyForTextColumns(t *testing.T) {
	src := &scriptedSource{pages: [][]map[string]any{{contract("CO1.PCCNTR.1", "2016-01-29T12:06:39.139", "Objeto", "")}}}
	if _, err := collect(t, src.start(t), nil, textsPageSize); err != nil {
		t.Fatal(err)
	}
	if len(src.queries) != 2 {
		t.Fatalf("made %d requests, want one per phase", len(src.queries))
	}
	want := []struct{ where, order string }{
		{"ultima_actualizacion IS NOT NULL", "ultima_actualizacion,id_contrato"},
		{"ultima_actualizacion IS NULL", "id_contrato"},
	}
	for i, q := range src.queries {
		if q.Get("$select") != "id_contrato,objeto_del_contrato,descripcion_del_proceso,ultima_actualizacion" ||
			q.Get("$limit") != "50000" || q.Get("$offset") != "0" {
			t.Errorf("query %d = %v, want the four text columns in pages of 50000", i, q)
		}
		if q.Get("$where") != want[i].where || q.Get("$order") != want[i].order {
			t.Errorf("query %d where/order = %q/%q, want %q/%q", i, q.Get("$where"), q.Get("$order"), want[i].where, want[i].order)
		}
	}
}

func TestContractTextsWalksKeysetAcrossPhases(t *testing.T) {
	t1, t2, t3 := "2020-01-01T00:00:00.000", "2021-05-06T07:08:09.123", "2022-01-01T00:00:00.000"
	src := &scriptedSource{pages: [][]map[string]any{
		{contract("A", t1, "a", ""), contract("B", t2, "b", "")},
		// B is read again at the boundary date and must not count twice.
		{contract("B", t2, "b", ""), contract("C", t3, "c", "")},
		{contract("C", t3, "c", "")},
		{contract("D", "", "d", ""), contract("E", "", "e", "")},
		{contract("F", "", "f", "")},
	}}
	ids, err := collect(t, src.start(t), nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"A", "B", "C", "D", "E", "F"}; !slices.Equal(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
	want := []string{
		"ultima_actualizacion IS NOT NULL",
		"ultima_actualizacion >= '" + t2 + "'",
		"ultima_actualizacion >= '" + t3 + "'",
		"ultima_actualizacion IS NULL",
		"ultima_actualizacion IS NULL AND id_contrato > 'E'",
	}
	if got := src.wheres(); !slices.Equal(got, want) {
		t.Errorf("where clauses = %q, want %q", got, want)
	}
}

func TestContractTextsResumesFromSince(t *testing.T) {
	since := time.Date(2026, 11, 20, 13, 27, 9, 786_000_000, time.UTC)
	src := &scriptedSource{}
	if _, err := collect(t, src.start(t), &since, 2); err != nil {
		t.Fatal(err)
	}
	if got, want := src.wheres()[0], "ultima_actualizacion >= '2026-11-20T08:27:09.786'"; got != want {
		t.Errorf("first where = %q, want %q (source dates are Bogotá local time)", got, want)
	}
}

func TestContractTextsFailsWithoutProgress(t *testing.T) {
	at := "2020-01-01T00:00:00.000"
	full := []map[string]any{contract("A", at, "a", ""), contract("B", at, "b", "")}
	src := &scriptedSource{pages: [][]map[string]any{full, full}}
	if _, err := collect(t, src.start(t), nil, 2); err == nil || !strings.Contains(err.Error(), "share ultima_actualizacion") {
		t.Errorf("err = %v, want the page of tied dates reported", err)
	}
}

func TestContractTextsReportsSourceErrors(t *testing.T) {
	src := &scriptedSource{failAt: 1}
	if _, err := collect(t, src.start(t), nil, 2); err == nil || !strings.Contains(err.Error(), "status 400") {
		t.Errorf("err = %v, want the source status", err)
	}
}

func TestContractTextsRejectsRowsThatBreakTheSchema(t *testing.T) {
	for name, row := range map[string]map[string]any{
		"no id":         contract("", "2020-01-01T00:00:00.000", "a", ""),
		"bad date":      contract("A", "29/01/2016", "a", ""),
		"date as array": {"id_contrato": "A", "ultima_actualizacion": []any{"x"}},
	} {
		if _, err := textRows([]map[string]any{row}); err == nil {
			t.Errorf("%s: textRows accepted the row", name)
		}
	}
	src := &scriptedSource{pages: [][]map[string]any{{contract("A", "", "a", "")}}}
	if _, err := collect(t, src.start(t), nil, 2); err == nil {
		t.Error("an undated row in the dated phase was accepted")
	}
}

func TestContractTextsScrubsAndNormalizes(t *testing.T) {
	rows, err := textRows([]map[string]any{
		contract("A", "", "Servicios de  C.C. "+contractDoc+" en Pasto", "Apoyo   JURÍDICO"),
		contract("B", "", "Mismo texto", "MISMO   texto"),
		contract("C", "", "", "Solo descripción"),
		contract("D", "", "", ""),
		{"id_contrato": "E", "objeto_del_contrato": json.Number("12"), "nombre_supervisor": "Fulano"},
		contract("F", "", "C.C.\v"+contractDoc+" x", "CC\x00"+contractDoc+" y"),
		contract("G", "", "cédula\u2028"+contractDoc, ""),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"A": "servicios de c.c. [doc] en pasto apoyo jurídico",
		"B": "mismo texto",
		"C": "solo descripción",
		"D": "",
		"E": "",
		"F": "c.c. [doc] x cc[doc] y",
		"G": "cédula [doc]",
	}
	for _, r := range rows {
		if r.body != want[r.id] {
			t.Errorf("%s: body = %q, want %q", r.id, r.body, want[r.id])
		}
		if strings.Contains(r.body, "123") || strings.Contains(r.body, "fulano") {
			t.Errorf("%s: body %q kept a document or a column outside the allowlist", r.id, r.body)
		}
	}
	if rows[0].objectChars != 33 || rows[0].objectWords != 6 {
		t.Errorf("object length of A = %d chars, %d words; want 33 and 6", rows[0].objectChars, rows[0].objectWords)
	}
}

func TestContractTextsPercentiles(t *testing.T) {
	h := histogram{}
	for v := 1; v <= 100; v++ {
		h.add(v)
	}
	if got, want := h.percentiles(), (Percentiles{P10: 10, P50: 50, P90: 90, P99: 99}); got != want {
		t.Errorf("percentiles of 1..100 = %+v, want %+v", got, want)
	}
	skewed := histogram{}
	skewed.add(3)
	for range 9 {
		skewed.add(1)
	}
	if got, want := skewed.percentiles(), (Percentiles{P10: 1, P50: 1, P90: 1, P99: 3}); got != want {
		t.Errorf("percentiles = %+v, want %+v", got, want)
	}
	if got := (histogram{}).percentiles(); got != (Percentiles{}) {
		t.Errorf("percentiles of nothing = %+v, want zeros", got)
	}
}

func TestContractTextsQuotesStringLiterals(t *testing.T) {
	if got, want := soqlString("CO1.PCCNTR.1' OR 'x'='x"), "'CO1.PCCNTR.1'' OR ''x''=''x'"; got != want {
		t.Errorf("soqlString = %s, want %s", got, want)
	}
}

func TestContractTextsPrefetchStopsWithTheConsumer(t *testing.T) {
	src := &scriptedSource{pages: [][]map[string]any{
		{contract("A", "2020-01-01T00:00:00.000", "a", ""), contract("B", "2020-01-02T00:00:00.000", "b", "")},
		{contract("C", "2020-01-03T00:00:00.000", "c", ""), contract("D", "2020-01-04T00:00:00.000", "d", "")},
	}}
	client := src.start(t)
	pages := prefetch(t.Context(), func(ctx context.Context) iter.Seq2[textPage, error] {
		return contractTextPages(ctx, client, "jbjy-vk9h", nil, 2)
	})
	for p, err := range pages {
		if err != nil || len(p.rows) != 2 || p.rows[0].id != "A" {
			t.Fatalf("first page = %+v, %v", p, err)
		}
		break
	}
	// The reader is at most one page ahead and has stopped by the time the
	// loop returns: one request in flight and one page buffered.
	if n := len(src.wheres()); n > 3 {
		t.Errorf("made %d requests after the consumer stopped at the first page", n)
	}
}

func TestContractTextsRejectsMissingDependencies(t *testing.T) {
	ok := Deps{Socrata: socrata.New(socrata.Options{BaseURL: "https://www.datos.gov.co"})}
	ok.Config.Datasets = map[string]string{"contracts": "jbjy-vk9h"}
	noClient, noDataset := ok, ok
	noClient.Socrata = nil
	noDataset.Config.Datasets = nil
	for name, d := range map[string]Deps{"no catalog": ok, "no client": noClient, "no dataset": noDataset} {
		if _, err := RunContractTexts(t.Context(), d, nil); err == nil {
			t.Errorf("%s: RunContractTexts accepted the dependencies", name)
		}
	}
}

func TestContractTextsRowsPerSecond(t *testing.T) {
	if got := (TextsReport{RowsSeen: 3000, Elapsed: 10 * time.Second}).RowsPerSecond(); got != 300 {
		t.Errorf("RowsPerSecond = %v, want 300", got)
	}
	if got := (TextsReport{RowsSeen: 3000}).RowsPerSecond(); got != 0 {
		t.Errorf("RowsPerSecond without elapsed time = %v, want 0", got)
	}
}

func TestContractTextsBatchKeepsEachContractAndTextOnce(t *testing.T) {
	b := newTextBatch([]textRow{
		{id: "A", body: "old"}, {id: "B", body: "shared"}, {id: "C", body: "shared"}, {id: "D"}, {id: "A", body: "new"},
	})
	if !slices.Equal(b.docIDs, []string{"A", "C", "B"}) || !slices.Equal(b.bodies, []string{"new", "shared"}) ||
		!slices.Equal(b.emptyIDs, []string{"D"}) {
		t.Errorf("batch = docs %v, bodies %v, empty %v; want the last version of each contract and each text once",
			b.docIDs, b.bodies, b.emptyIDs)
	}
}
