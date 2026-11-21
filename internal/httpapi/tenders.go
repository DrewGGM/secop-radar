package httpapi

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/search"
)

// tenderSearcher is what GET /v1/tenders needs from search.Service.
type tenderSearcher interface {
	Search(ctx context.Context, r search.Request) (search.Response, error)
}

// tenderCatalog reads what each hit shows and how fresh the tenders are.
type tenderCatalog interface {
	// Tenders returns the open tenders among ids, keyed by id.
	Tenders(ctx context.Context, ids []string) (map[string]tenderResult, error)
	// TendersUpdatedAt is the watermark of the last successful tenders
	// ingestion, or nil when there is none.
	TendersUpdatedAt(ctx context.Context) (*time.Time, error)
}

// maxQueryLength bounds q, in characters, so a request cannot make the
// database parse an arbitrarily long text.
const maxQueryLength = 500

// Attribution and license that CC BY-SA 4.0 requires on every response with
// data from datos.gov.co (FR-4).
const (
	sourceAttribution = "Fuente: Portal de Datos Abiertos www.datos.gov.co"
	sourceLicense     = "CC BY-SA 4.0"
	sourceNoData      = "sin datos"
)

type source struct {
	Attribution string `json:"attribution"`
	License     string `json:"license"`
	UpdatedAt   string `json:"updated_at"`
}

func newSource(updatedAt *time.Time) source {
	s := source{Attribution: sourceAttribution, License: sourceLicense, UpdatedAt: sourceNoData}
	if updatedAt != nil {
		s.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
	}
	return s
}

// tenderResult is one tender as GET /v1/tenders shows it (FR-7). The catalog
// fills the tender's fields; Score and Ranks come from the search hit.
type tenderResult struct {
	ID         string         `json:"id"`
	Title      *string        `json:"title"`
	Buyer      *string        `json:"buyer"`
	Department *string        `json:"department"`
	BasePrice  *float64       `json:"base_price"`
	BidsDueAt  time.Time      `json:"bids_due_at"`
	Method     *string        `json:"method"`
	URL        *string        `json:"url"`
	Score      float64        `json:"score"`
	Ranks      map[string]int `json:"ranks"`
}

type tenderSearchResponse struct {
	Results    []tenderResult `json:"results"`
	Variant    search.Variant `json:"variant"`
	Degraded   bool           `json:"degraded"`
	NextCursor *string        `json:"next_cursor"`
	Source     source         `json:"source"`
}

func searchTenders(searcher tenderSearcher, catalog tenderCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := parseTenderSearch(r.URL.Query())
		if err != nil {
			WriteError(w, r, err)
			return
		}
		resp, err := searcher.Search(r.Context(), req)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		results, err := tenderResults(r.Context(), catalog, resp.Hits)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		updatedAt, err := catalog.TendersUpdatedAt(r.Context())
		if err != nil {
			WriteError(w, r, err)
			return
		}
		out := tenderSearchResponse{Results: results, Variant: resp.Variant, Degraded: resp.Degraded, Source: newSource(updatedAt)}
		if resp.NextCursor != "" {
			out.NextCursor = &resp.NextCursor
		}
		writeJSON(w, r, http.StatusOK, out)
	}
}

// parseTenderSearch validates the query string at the edge, so every problem
// is reported with the parameter that caused it.
func parseTenderSearch(v url.Values) (search.Request, error) {
	q := strings.TrimSpace(v.Get("q"))
	if q == "" {
		return search.Request{}, invalidArgument("q", "Escriba qué busca: el parámetro q no puede estar vacío.")
	}
	if utf8.RuneCountInString(q) > maxQueryLength {
		return search.Request{}, invalidArgument("q", fmt.Sprintf("La búsqueda admite hasta %d caracteres.", maxQueryLength))
	}
	variant, err := search.ParseVariant(v.Get("variant"))
	if err != nil {
		return search.Request{}, err
	}
	filters, err := parseTenderFilters(v)
	if err != nil {
		return search.Request{}, err
	}
	limit, err := parseLimit(v.Get("limit"))
	if err != nil {
		return search.Request{}, err
	}
	return search.Request{
		Corpus:  search.CorpusTenders,
		Query:   q,
		Filters: filters,
		Variant: variant,
		Limit:   limit,
		Cursor:  v.Get("cursor"),
	}, nil
}

func parseTenderFilters(v url.Values) (search.Filters, error) {
	f := search.Filters{
		Department: strings.TrimSpace(v.Get("department")),
		Method:     v.Get("method"),
		UNSPSC:     v.Get("unspsc"),
	}
	var err error
	if f.ValueMin, err = parseAmount(v, "value_min"); err != nil {
		return search.Filters{}, err
	}
	if f.ValueMax, err = parseAmount(v, "value_max"); err != nil {
		return search.Filters{}, err
	}
	if s := v.Get("due_before"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return search.Filters{}, invalidArgument("due_before", "due_before debe ser una fecha RFC 3339, por ejemplo 2027-01-31T23:59:59-05:00.")
		}
		f.DueBefore = &t
	}
	return f, nil
}

func parseAmount(v url.Values, field string) (*float64, error) {
	s := v.Get(field)
	if s == "" {
		return nil, nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil, invalidArgument(field, field+" debe ser un número de pesos, por ejemplo 50000000.")
	}
	return &n, nil
}

// maxPageSize mirrors the cap search applies, so a larger limit is reported
// instead of silently shortened.
const maxPageSize = 100

func parseLimit(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxPageSize {
		return 0, invalidArgument("limit", fmt.Sprintf("limit debe ser un entero entre 1 y %d.", maxPageSize))
	}
	return n, nil
}

// tenderResults joins the hits with the catalog, keeping the hits' order. A
// tender that closed or vanished since the search is left out.
func tenderResults(ctx context.Context, catalog tenderCatalog, hits []search.Hit) ([]tenderResult, error) {
	results := make([]tenderResult, 0, len(hits))
	if len(hits) == 0 {
		return results, nil
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.DocID
	}
	byID, err := catalog.Tenders(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		t, ok := byID[h.DocID]
		if !ok {
			continue
		}
		t.Score, t.Ranks = h.Score, h.Ranks
		results = append(results, t)
	}
	return results, nil
}

// tendersByIDSQL reads the fields a result shows. A tender whose due date
// was removed after the search is no longer open, so it is skipped.
const tendersByIDSQL = `
SELECT t.tender_id, t.title, b.name, b.department, t.base_price::float8, t.bids_due_at, t.method, t.url
FROM tender t
LEFT JOIN buyer b ON b.buyer_id = t.buyer_id
WHERE t.tender_id = ANY($1::text[]) AND t.bids_due_at IS NOT NULL
LIMIT $2`

// tendersUpdatedAtSQL skips runs without a watermark: a run that found no
// new rows does not make the data older than the run before it.
const tendersUpdatedAtSQL = `
SELECT watermark
FROM ingest_run
WHERE dataset = 'tenders' AND status = 'succeeded' AND watermark IS NOT NULL
ORDER BY finished_at DESC
LIMIT 1`

// pgTenderCatalog reads tenders, buyers and ingestion runs from PostgreSQL.
type pgTenderCatalog struct {
	pool *pgxpool.Pool
}

func (c pgTenderCatalog) Tenders(ctx context.Context, ids []string) (map[string]tenderResult, error) {
	rows, err := c.pool.Query(ctx, tendersByIDSQL, ids, len(ids))
	if err != nil {
		return nil, fmt.Errorf("read %d tenders: %w", len(ids), err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (tenderResult, error) {
		var t tenderResult
		err := row.Scan(&t.ID, &t.Title, &t.Buyer, &t.Department, &t.BasePrice, &t.BidsDueAt, &t.Method, &t.URL)
		t.BidsDueAt = t.BidsDueAt.UTC()
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("read %d tenders: %w", len(ids), err)
	}
	byID := make(map[string]tenderResult, len(found))
	for _, t := range found {
		byID[t.ID] = t
	}
	return byID, nil
}

func (c pgTenderCatalog) TendersUpdatedAt(ctx context.Context) (*time.Time, error) {
	rows, err := c.pool.Query(ctx, tendersUpdatedAtSQL)
	if err != nil {
		return nil, fmt.Errorf("read tenders watermark: %w", err)
	}
	marks, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return nil, fmt.Errorf("read tenders watermark: %w", err)
	}
	if len(marks) == 0 {
		return nil, nil
	}
	return &marks[0], nil
}
