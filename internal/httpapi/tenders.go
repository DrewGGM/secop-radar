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

// searchService is what the search routes need from search.Service.
type searchService interface {
	Search(ctx context.Context, r search.Request) (search.Response, error)
}

// tenderCatalog reads what each hit shows and how fresh the tenders are.
type tenderCatalog interface {
	// Tenders returns the tenders among ids that still exist and have a due
	// date, keyed by id. It does not compare the date with the clock: the
	// search already did.
	Tenders(ctx context.Context, ids []string) (map[string]tenderResult, error)
	// TendersUpdatedAt is the watermark of the last successful tenders
	// ingestion, or nil when there is none.
	TendersUpdatedAt(ctx context.Context) (*time.Time, error)
}

// Lengths, in characters, of the text parameters: a request cannot make the
// database parse or compare an arbitrarily long text (api/openapi.yaml
// declares the same maxLength). A cursor is the base64 of an offset.
const (
	maxQueryLength  = 500
	maxFilterLength = 100
	maxCursorLength = 32
)

// searchTimeout bounds the whole search, catalog reads included: 5 s per
// statement is the database budget of architecture.md §10, and a request
// that runs out of it answers 503 instead of holding a pool connection.
const searchTimeout = 5 * time.Second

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

func searchTenders(searcher searchService, catalog tenderCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := parseTenderSearch(r.URL.Query())
		if err != nil {
			WriteError(w, r, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
		defer cancel()
		resp, err := searcher.Search(ctx, req)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		results, err := tenderResults(ctx, catalog, resp.Hits)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		updatedAt, err := catalog.TendersUpdatedAt(ctx)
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
	req, err := parseSearch(v, search.CorpusTenders, false)
	if err != nil {
		return search.Request{}, err
	}
	if req.Filters, err = parseTenderFilters(v); err != nil {
		return search.Request{}, err
	}
	return req, nil
}

// parseSearch validates the parameters every search shares: q, variant among
// those corpus serves in this deployment, limit and cursor.
func parseSearch(v url.Values, corpus search.Corpus, lab bool) (search.Request, error) {
	q, err := textParam(v, "q", maxQueryLength)
	if err != nil {
		return search.Request{}, err
	}
	if q = strings.TrimSpace(q); q == "" {
		return search.Request{}, invalidArgument("q", "Escriba qué busca: el parámetro q no puede estar vacío.")
	}
	variant, err := search.ParseVariant(v.Get("variant"), search.Variants(corpus, lab))
	if err != nil {
		return search.Request{}, err
	}
	limit, err := parseLimit(v.Get("limit"))
	if err != nil {
		return search.Request{}, err
	}
	cursor, err := textParam(v, "cursor", maxCursorLength)
	if err != nil {
		return search.Request{}, err
	}
	return search.Request{Corpus: corpus, Query: q, Variant: variant, Limit: limit, Cursor: cursor}, nil
}

// textParam returns the parameter field when it is valid UTF-8 without a NUL
// byte, which PostgreSQL rejects in a text value, and of at most maxLength
// characters, counted before any trimming as the contract counts them.
func textParam(v url.Values, field string, maxLength int) (string, error) {
	s := v.Get(field)
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return "", invalidArgument(field, field+" tiene caracteres no válidos.")
	}
	if utf8.RuneCountInString(s) > maxLength {
		return "", invalidArgument(field, fmt.Sprintf("%s admite hasta %d caracteres.", field, maxLength))
	}
	return s, nil
}

func parseTenderFilters(v url.Values) (search.Filters, error) {
	var f search.Filters
	var err error
	if f.Department, err = textParam(v, "department", maxFilterLength); err != nil {
		return search.Filters{}, err
	}
	f.Department = strings.TrimSpace(f.Department)
	if f.Method, err = textParam(v, "method", maxFilterLength); err != nil {
		return search.Filters{}, err
	}
	if f.UNSPSC, err = textParam(v, "unspsc", maxFilterLength); err != nil {
		return search.Filters{}, err
	}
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

// parseLimit reports a limit above the cap search applies instead of letting
// it be silently shortened.
func parseLimit(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > search.MaxLimit {
		return 0, invalidArgument("limit", fmt.Sprintf("limit debe ser un entero entre 1 y %d.", search.MaxLimit))
	}
	return n, nil
}

// tenderResults joins the hits with the catalog, keeping the hits' order. A
// tender that vanished or lost its due date since the search is left out; one
// whose due date passed in between is kept, since that window lasts no
// longer than the request.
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
// was removed after the search is never open, so it is skipped.
const tendersByIDSQL = `
SELECT t.tender_id, t.title, b.name, b.department, t.base_price::float8, t.bids_due_at, t.method, t.url
FROM tender t
LEFT JOIN buyer b ON b.buyer_id = t.buyer_id
WHERE t.tender_id = ANY($1::text[]) AND t.bids_due_at IS NOT NULL
LIMIT $2`

// updatedAtSQL skips runs without a watermark: a run that found no new rows
// does not make the data older than the run before it.
const updatedAtSQL = `
SELECT watermark
FROM ingest_run
WHERE dataset = $1 AND status = 'succeeded' AND watermark IS NOT NULL
ORDER BY finished_at DESC
LIMIT 1`

// datasetUpdatedAt is the watermark of the last successful run of dataset, or nil
// when there is none.
func datasetUpdatedAt(ctx context.Context, pool *pgxpool.Pool, dataset string) (*time.Time, error) {
	rows, err := pool.Query(ctx, updatedAtSQL, dataset)
	if err != nil {
		return nil, fmt.Errorf("read %s watermark: %w", dataset, err)
	}
	marks, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return nil, fmt.Errorf("read %s watermark: %w", dataset, err)
	}
	if len(marks) == 0 {
		return nil, nil
	}
	return &marks[0], nil
}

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
	return datasetUpdatedAt(ctx, c.pool, "tenders")
}
