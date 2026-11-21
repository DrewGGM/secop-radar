package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"secop-radar/internal/platform"
	"secop-radar/internal/search"
)

type fakeSearcher struct {
	resp  search.Response
	err   error
	calls []search.Request
}

func (f *fakeSearcher) Search(_ context.Context, r search.Request) (search.Response, error) {
	f.calls = append(f.calls, r)
	if f.err != nil {
		return search.Response{}, f.err
	}
	resp := f.resp
	if resp.Variant == "" {
		resp.Variant = search.VariantFTS
	}
	return resp, nil
}

type fakeCatalog struct {
	rows      map[string]tenderResult
	updatedAt *time.Time
	err       error
	asked     [][]string
}

func (f *fakeCatalog) Tenders(_ context.Context, ids []string) (map[string]tenderResult, error) {
	f.asked = append(f.asked, ids)
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]tenderResult{}
	for _, id := range ids {
		if t, ok := f.rows[id]; ok {
			out[id] = t
		}
	}
	return out, nil
}

func (f *fakeCatalog) TendersUpdatedAt(context.Context) (*time.Time, error) {
	return f.updatedAt, f.err
}

func ptr[T any](v T) *T { return &v }

var (
	watermark   = time.Date(2026, 11, 19, 8, 51, 4, 0, time.UTC)
	errDatabase = errors.New(`fts search tenders: ERROR: relation "indexed_text" does not exist (SQLSTATE 42P01)`)
	catalogRows = map[string]tenderResult{
		"CO1.REQ.1": {
			ID: "CO1.REQ.1", Title: ptr("Suministro de papelería"), Buyer: ptr("Alcaldía de Medellín"),
			Department: ptr("Antioquia"), BasePrice: ptr(25000000.0), BidsDueAt: time.Date(2027, 1, 30, 17, 0, 0, 0, time.UTC),
			Method: ptr("Mínima cuantía"), URL: ptr("https://community.secop.gov.co/Public/Tendering/OpportunityDetail/Index?noticeUID=CO1.NTC.1"),
		},
		// A tender with every optional field empty in the source.
		"CO1.REQ.2": {ID: "CO1.REQ.2", BidsDueAt: time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)},
	}
	twoHits = search.Response{
		Hits: []search.Hit{
			{DocKind: "tender", DocID: "CO1.REQ.2", TextID: "aa", Score: 0.9, Ranks: map[string]int{"fts": 1}},
			{DocKind: "tender", DocID: "CO1.REQ.1", TextID: "bb", Score: 0.5, Ranks: map[string]int{"fts": 2}},
		},
		Variant:    search.VariantFTS,
		NextCursor: "MjA",
	}
)

type apiServer struct {
	handler http.Handler
}

// newAPIServer builds the real handler around searcher and catalog. A nil
// catalog or searcher stands for routes that do not reach them.
func newAPIServer(t *testing.T, searcher tenderSearcher, catalog *fakeCatalog) apiServer {
	t.Helper()
	d := handlerDeps{db: downDB(t), search: searcher}
	if catalog != nil {
		d.catalog = catalog
	}
	log := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	return apiServer{handler: newHandler(log, prometheus.NewRegistry(), d)}
}

// get serves path and checks the response against api/openapi.yaml.
func (s apiServer) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	assertConforms(t, req, rec)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body is not JSON: %v\n%s", err, rec.Body)
	}
	return v
}

func TestTendersResultsCarryTheirFields(t *testing.T) {
	updated := watermark
	s := newAPIServer(t, &fakeSearcher{resp: twoHits}, &fakeCatalog{rows: catalogRows, updatedAt: &updated})
	rec := s.get(t, "/v1/tenders?q=papeleria")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", rec.Code, rec.Body)
	}
	got := decode[tenderSearchResponse](t, rec)

	if len(got.Results) != 2 || got.Results[0].ID != "CO1.REQ.2" || got.Results[1].ID != "CO1.REQ.1" {
		t.Fatalf("results = %+v, want CO1.REQ.2 then CO1.REQ.1, the order of the hits", got.Results)
	}
	want := catalogRows["CO1.REQ.1"]
	want.Score, want.Ranks = 0.5, map[string]int{"fts": 2}
	if !reflect.DeepEqual(got.Results[1], want) {
		t.Errorf("result = %+v\nwant     %+v", got.Results[1], want)
	}
	if got.Variant != search.VariantFTS || got.Degraded {
		t.Errorf("variant, degraded = %q, %v; want fts, false", got.Variant, got.Degraded)
	}
	if got.NextCursor == nil || *got.NextCursor != "MjA" {
		t.Errorf("next_cursor = %v, want MjA", got.NextCursor)
	}
}

func TestTendersNullFieldsAreExplicit(t *testing.T) {
	s := newAPIServer(t, &fakeSearcher{resp: search.Response{Hits: twoHits.Hits[:1]}}, &fakeCatalog{rows: catalogRows})
	body := s.get(t, "/v1/tenders?q=papeleria").Body.String()
	for _, field := range []string{`"title":null`, `"buyer":null`, `"base_price":null`, `"method":null`, `"url":null`, `"next_cursor":null`} {
		if !strings.Contains(body, field) {
			t.Errorf("body lacks %s: %s", field, body)
		}
	}
}

func TestTendersUpdatedAtIsTheWatermark(t *testing.T) {
	updated := time.Date(2026, 11, 19, 3, 51, 4, 0, time.FixedZone("COT", -5*3600))
	s := newAPIServer(t, &fakeSearcher{}, &fakeCatalog{updatedAt: &updated})
	got := decode[tenderSearchResponse](t, s.get(t, "/v1/tenders?q=papeleria"))
	want := source{Attribution: sourceAttribution, License: sourceLicense, UpdatedAt: "2026-11-19T08:51:04Z"}
	if got.Source != want {
		t.Fatalf("source = %+v, want %+v", got.Source, want)
	}
}

func TestTendersWithoutIngestionSaySinDatos(t *testing.T) {
	s := newAPIServer(t, &fakeSearcher{}, &fakeCatalog{})
	got := decode[tenderSearchResponse](t, s.get(t, "/v1/tenders?q=papeleria"))
	if got.Source.UpdatedAt != "sin datos" || got.Source.Attribution != sourceAttribution {
		t.Fatalf("source = %+v, want attribution and updated_at \"sin datos\"", got.Source)
	}
	if got.Results == nil {
		t.Error("results is null; want an empty list")
	}
}

func TestTendersPassFiltersToSearch(t *testing.T) {
	searcher := &fakeSearcher{}
	s := newAPIServer(t, searcher, &fakeCatalog{})
	s.get(t, "/v1/tenders?q=+papeler%C3%ADa+&department=Antioquia&method=M%C3%ADnima+cuant%C3%ADa&unspsc=44121600"+
		"&value_min=1000000&value_max=5e7&due_before=2027-01-31T23:59:59-05:00&variant=fts&limit=10&cursor=MjA")
	if len(searcher.calls) != 1 {
		t.Fatalf("Search called %d times, want 1", len(searcher.calls))
	}
	want := search.Request{
		Corpus: search.CorpusTenders,
		Query:  "papelería",
		Filters: search.Filters{
			Department: "Antioquia", Method: "Mínima cuantía", UNSPSC: "44121600",
			ValueMin: ptr(1000000.0), ValueMax: ptr(5e7),
			DueBefore: ptr(time.Date(2027, 2, 1, 4, 59, 59, 0, time.UTC)),
		},
		Variant: search.VariantFTS,
		Limit:   10,
		Cursor:  "MjA",
	}
	got := searcher.calls[0]
	if !got.Filters.DueBefore.Equal(*want.Filters.DueBefore) {
		t.Errorf("DueBefore = %v, want %v", got.Filters.DueBefore, want.Filters.DueBefore)
	}
	got.Filters.DueBefore, want.Filters.DueBefore = nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request = %+v\nwant      %+v", got, want)
	}
}

func TestTendersWithoutQueryAre400(t *testing.T) {
	for _, path := range []string{"/v1/tenders", "/v1/tenders?q=", "/v1/tenders?q=+%20+"} {
		t.Run(path, func(t *testing.T) {
			searcher := &fakeSearcher{}
			rec := newAPIServer(t, searcher, &fakeCatalog{}).get(t, path)
			assertInvalidArgument(t, rec, "q")
			if len(searcher.calls) != 0 {
				t.Error("an invalid request reached the search")
			}
		})
	}
}

func TestTendersQueryLongerThan500CharactersIs400(t *testing.T) {
	s := newAPIServer(t, &fakeSearcher{}, &fakeCatalog{})
	// ñ takes two bytes: the limit counts characters, not bytes.
	if rec := s.get(t, "/v1/tenders?q="+strings.Repeat("ñ", 500)); rec.Code != http.StatusOK {
		t.Fatalf("500 characters: status = %d, want 200; body %s", rec.Code, rec.Body)
	}
	assertInvalidArgument(t, s.get(t, "/v1/tenders?q="+strings.Repeat("ñ", 501)), "q")
}

func TestTendersUnknownVariantIs400WithTheValidOnes(t *testing.T) {
	rec := newAPIServer(t, &fakeSearcher{}, &fakeCatalog{}).get(t, "/v1/tenders?q=papeleria&variant=xyz")
	env := assertInvalidArgument(t, rec, "variant")
	if !strings.Contains(env.Error.Message, string(search.VariantFTS)) {
		t.Errorf("message %q does not list the valid variants", env.Error.Message)
	}
}

func TestTendersInvalidCursorIs400(t *testing.T) {
	// The real service rejects a cursor it did not issue before touching the
	// database, which here is down.
	svc := search.NewService(downDB(t), platform.NewClock(nil))
	rec := newAPIServer(t, svc, &fakeCatalog{}).get(t, "/v1/tenders?q=papeleria&cursor=no-es-un-cursor")
	assertInvalidArgument(t, rec, "cursor")
}

func TestTendersMalformedParametersAre400(t *testing.T) {
	cases := map[string]string{
		"value_min=mucho":     "value_min",
		"value_max=NaN":       "value_max",
		"value_max=Inf":       "value_max",
		"due_before=mañana":   "due_before",
		"due_before=2027-1-1": "due_before",
		"limit=0":             "limit",
		"limit=101":           "limit",
		"limit=diez":          "limit",
	}
	for query, field := range cases {
		t.Run(query, func(t *testing.T) {
			rec := newAPIServer(t, &fakeSearcher{}, &fakeCatalog{}).get(t, "/v1/tenders?q=papeleria&"+query)
			assertInvalidArgument(t, rec, field)
		})
	}
}

func TestTendersSkipHitsNoLongerInCatalog(t *testing.T) {
	hits := search.Response{Hits: []search.Hit{{DocID: "CO1.REQ.gone", Score: 1}, twoHits.Hits[1]}}
	s := newAPIServer(t, &fakeSearcher{resp: hits}, &fakeCatalog{rows: catalogRows})
	got := decode[tenderSearchResponse](t, s.get(t, "/v1/tenders?q=papeleria"))
	if len(got.Results) != 1 || got.Results[0].ID != "CO1.REQ.1" {
		t.Fatalf("results = %+v, want only CO1.REQ.1", got.Results)
	}
}

func TestTendersWithoutHitsDoNotReadTheCatalog(t *testing.T) {
	catalog := &fakeCatalog{}
	newAPIServer(t, &fakeSearcher{}, catalog).get(t, "/v1/tenders?q=papeleria")
	if len(catalog.asked) != 0 {
		t.Fatalf("catalog asked for %v with no hits", catalog.asked)
	}
}

func TestTendersCatalogFailureIs500(t *testing.T) {
	quiet(t)
	rec := newAPIServer(t, &fakeSearcher{resp: twoHits}, &fakeCatalog{err: errDatabase}).get(t, "/v1/tenders?q=papeleria")
	if env := decode[errorBody](t, rec); rec.Code != http.StatusInternalServerError || env.Error.Code != codeInternal {
		t.Fatalf("status, code = %d, %s; want 500, INTERNAL", rec.Code, env.Error.Code)
	}
}

func TestTendersUnencodableNumberIs500(t *testing.T) {
	quiet(t)
	rows := map[string]tenderResult{"CO1.REQ.1": {ID: "CO1.REQ.1", BasePrice: ptr(math.NaN())}}
	hits := search.Response{Hits: twoHits.Hits[1:]}
	rec := newAPIServer(t, &fakeSearcher{resp: hits}, &fakeCatalog{rows: rows}).get(t, "/v1/tenders?q=papeleria")
	if env := decode[errorBody](t, rec); rec.Code != http.StatusInternalServerError || env.Error.Code != codeInternal {
		t.Fatalf("status, code = %d, %s; want 500, INTERNAL", rec.Code, env.Error.Code)
	}
}

func assertInvalidArgument(t *testing.T, rec *httptest.ResponseRecorder, field string) errorBody {
	t.Helper()
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body)
	}
	env := decode[errorBody](t, rec)
	if env.Error.Code != codeInvalidArgument || env.Error.Details["field"] != field || env.Error.Message == "" {
		t.Fatalf("error = %+v, want INVALID_ARGUMENT with a message and details.field %q", env.Error, field)
	}
	return env
}
