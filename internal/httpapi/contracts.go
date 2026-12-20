package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/search"
)

// contractCatalog says how fresh the contract texts are.
type contractCatalog interface {
	// ContractsUpdatedAt is the watermark of the last successful load of
	// contract texts, or nil when there is none.
	ContractsUpdatedAt(ctx context.Context) (*time.Time, error)
}

// contractResult is one contract as GET /v1/contracts shows it: the catalog
// has no contract table yet (T-014), so a result is the contract id and the
// text it was found by.
type contractResult struct {
	ID     string         `json:"id"`
	TextID string         `json:"text_id"`
	Score  float64        `json:"score"`
	Ranks  map[string]int `json:"ranks"`
}

type contractSearchResponse struct {
	Results    []contractResult `json:"results"`
	Variant    search.Variant   `json:"variant"`
	Degraded   bool             `json:"degraded"`
	NextCursor *string          `json:"next_cursor"`
	Source     source           `json:"source"`
}

// searchContracts serves GET /v1/contracts (FR-8). lab exposes the
// laboratory-only variants.
func searchContracts(searcher searchService, catalog contractCatalog, lab bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, err := parseSearch(r.URL.Query(), search.CorpusContracts, lab)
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
		updatedAt, err := catalog.ContractsUpdatedAt(ctx)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		out := contractSearchResponse{
			Results:  make([]contractResult, len(resp.Hits)),
			Variant:  resp.Variant,
			Degraded: resp.Degraded,
			Source:   newSource(updatedAt),
		}
		for i, h := range resp.Hits {
			out.Results[i] = contractResult{ID: h.DocID, TextID: h.TextID, Score: h.Score, Ranks: h.Ranks}
		}
		if resp.NextCursor != "" {
			out.NextCursor = &resp.NextCursor
		}
		writeJSON(w, r, http.StatusOK, out)
	}
}

// pgContractCatalog reads the ingestion runs of contract texts.
type pgContractCatalog struct {
	pool *pgxpool.Pool
}

// contractTextsRun is the ingest_run.dataset of the loads of contract texts.
const contractTextsRun = "contract_texts"

func (c pgContractCatalog) ContractsUpdatedAt(ctx context.Context) (*time.Time, error) {
	return datasetUpdatedAt(ctx, c.pool, contractTextsRun)
}
