package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"secop-radar/internal/embed"
	"secop-radar/internal/platform"
	"secop-radar/internal/search"
)

type fakeContracts struct {
	updatedAt *time.Time
	err       error
}

func (f fakeContracts) ContractsUpdatedAt(context.Context) (*time.Time, error) {
	return f.updatedAt, f.err
}

// newContractsServer builds the real handler around searcher; lab exposes
// the laboratory-only variants.
func newContractsServer(t *testing.T, searcher searchService, contracts fakeContracts, lab bool) apiServer {
	t.Helper()
	d := handlerDeps{db: downDB(t), search: searcher, contracts: contracts, lab: lab}
	log := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	return apiServer{handler: newHandler(log, prometheus.NewRegistry(), d)}
}

const (
	textA = "aa00000000000000000000000000000000000000000000000000000000000000"
	textB = "bb00000000000000000000000000000000000000000000000000000000000000"
)

var contractHits = search.Response{
	Hits: []search.Hit{
		{DocKind: "contract", DocID: "CO1.PCCNTR.1", TextID: textA, Score: 0.82, Ranks: map[string]int{"dense": 1}},
		{DocKind: "contract", DocID: "CO1.PCCNTR.7", TextID: textA, Score: 0.82, Ranks: map[string]int{"dense": 1}},
		{DocKind: "contract", DocID: "CO1.PCCNTR.3", TextID: textB, Score: 0.61, Ranks: map[string]int{"dense": 2}},
	},
	Variant:    search.VariantDense,
	NextCursor: "Mw",
}

func TestContractsResultsCarryTheTextID(t *testing.T) {
	updated := watermark
	rec := newContractsServer(t, &fakeSearcher{resp: contractHits}, fakeContracts{updatedAt: &updated}, false).
		get(t, "/v1/contracts?q=mantenimiento+de+vias&variant=dense")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", rec.Code, rec.Body)
	}
	got := decode[contractSearchResponse](t, rec)
	want := []contractResult{
		{ID: "CO1.PCCNTR.1", TextID: textA, Score: 0.82, Ranks: map[string]int{"dense": 1}},
		{ID: "CO1.PCCNTR.7", TextID: textA, Score: 0.82, Ranks: map[string]int{"dense": 1}},
		{ID: "CO1.PCCNTR.3", TextID: textB, Score: 0.61, Ranks: map[string]int{"dense": 2}},
	}
	if fmt.Sprint(got.Results) != fmt.Sprint(want) {
		t.Errorf("results = %+v\nwant      %+v", got.Results, want)
	}
	if got.Variant != search.VariantDense || got.NextCursor == nil || *got.NextCursor != "Mw" {
		t.Errorf("variant, next_cursor = %q, %v; want dense, Mw", got.Variant, got.NextCursor)
	}
	if got.Source.UpdatedAt != "2026-11-19T08:51:04Z" {
		t.Errorf("source.updated_at = %q, want the contract texts watermark", got.Source.UpdatedAt)
	}
}

func TestContractsSearchRequest(t *testing.T) {
	searcher := &fakeSearcher{}
	newContractsServer(t, searcher, fakeContracts{}, false).get(t, "/v1/contracts?q=+mantenimiento+de+vias+&variant=dense&limit=3&cursor=Mw")
	want := search.Request{Corpus: search.CorpusContracts, Query: "mantenimiento de vias", Variant: search.VariantDense, Limit: 3, Cursor: "Mw"}
	if len(searcher.calls) != 1 || fmt.Sprint(searcher.calls[0]) != fmt.Sprint(want) {
		t.Errorf("search requests = %+v, want %+v", searcher.calls, want)
	}
}

func TestContractsLabVariantsOnlyInTheLab(t *testing.T) {
	for _, v := range []search.Variant{search.VariantDenseBinOnly, search.VariantDenseHalfHNSW} {
		path := "/v1/contracts?q=vias&variant=" + string(v)
		env := assertInvalidArgument(t, newContractsServer(t, &fakeSearcher{}, fakeContracts{}, false).get(t, path), "variant")
		if !strings.Contains(env.Error.Message, "variantes válidas: fts, dense") || strings.Contains(env.Error.Message, "dense_") {
			t.Errorf("%s outside the lab: message %q should list only fts and dense", v, env.Error.Message)
		}
		searcher := &fakeSearcher{resp: search.Response{Variant: v}}
		if rec := newContractsServer(t, searcher, fakeContracts{}, true).get(t, path); rec.Code != http.StatusOK {
			t.Errorf("%s in the lab: status = %d; body %s", v, rec.Code, rec.Body)
		} else if searcher.calls[0].Variant != v {
			t.Errorf("%s in the lab: searched with %q", v, searcher.calls[0].Variant)
		}
	}
}

// Without an embedding provider the real service answers dense with
// embed.ErrUnavailable before touching the database, which here is down.
func TestContractsDenseWithoutProviderIs503(t *testing.T) {
	quiet(t)
	svc := search.NewService(downDB(t), nil, platform.NewClock(nil))
	rec := newContractsServer(t, svc, fakeContracts{}, false).get(t, "/v1/contracts?q=vias&variant=dense")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body %s", rec.Code, rec.Body)
	}
	env := decode[errorBody](t, rec)
	if env.Error.Code != codeUpstreamUnavailable || !strings.Contains(env.Error.Message, "variant=fts") {
		t.Errorf("error = %+v, want UPSTREAM_UNAVAILABLE pointing to variant=fts", env.Error)
	}
}

func TestContractsFailures(t *testing.T) {
	cases := []struct {
		name      string
		path      string
		searcher  searchService
		contracts fakeContracts
		want      int
	}{
		{"empty q", "/v1/contracts?q=+", &fakeSearcher{}, fakeContracts{}, http.StatusBadRequest},
		{"limit out of range", "/v1/contracts?q=a&limit=0", &fakeSearcher{}, fakeContracts{}, http.StatusBadRequest},
		{"provider failed", "/v1/contracts?q=a&variant=dense", &fakeSearcher{err: fmt.Errorf("dense search: embed query: %w", embed.ErrUnavailable)}, fakeContracts{}, http.StatusServiceUnavailable},
		{"database failed", "/v1/contracts?q=a", &fakeSearcher{err: errDatabase}, fakeContracts{}, http.StatusInternalServerError},
		{"watermark failed", "/v1/contracts?q=a", &fakeSearcher{}, fakeContracts{err: errDatabase}, http.StatusInternalServerError},
		{"out of time", "/v1/contracts?q=a", &fakeSearcher{err: errTimeout}, fakeContracts{}, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quiet(t)
			rec := newContractsServer(t, tc.searcher, tc.contracts, false).get(t, tc.path)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestContractsWithoutLoadSaySinDatos(t *testing.T) {
	rec := newContractsServer(t, &fakeSearcher{}, fakeContracts{}, false).get(t, "/v1/contracts?q=a")
	got := decode[contractSearchResponse](t, rec)
	if got.Source.UpdatedAt != sourceNoData || got.Results == nil || len(got.Results) != 0 || got.NextCursor != nil {
		t.Errorf("response = %+v; want no results as [], next_cursor null and updated_at %q", got, sourceNoData)
	}
}
