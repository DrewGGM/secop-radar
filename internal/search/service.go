package search

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/embed"
	"secop-radar/internal/platform"
)

// Corpus is the kind of document a search returns.
type Corpus string

const (
	// CorpusTenders searches open tenders only (FR-6).
	CorpusTenders Corpus = "tenders"
	// CorpusContracts searches the texts of contracts.
	CorpusContracts Corpus = "contracts"
)

// Filters narrow a search; zero values do not filter. Department is compared
// without regard to case or accents; Method and UNSPSC must match exactly.
type Filters struct {
	Department string
	Method     string
	UNSPSC     string
	ValueMin   *float64
	ValueMax   *float64
	DueBefore  *time.Time
}

// Request is one search. A zero Variant selects the default one; Limit is
// clamped to [1, MaxLimit] with defaultLimit for zero; Cursor is the
// NextCursor of the previous page, or empty for the first one.
type Request struct {
	Corpus  Corpus
	Query   string
	Filters Filters
	Variant Variant
	Limit   int
	Cursor  string
}

// Hit is one document in the results. Documents that share a text carry the
// same TextID (hexadecimal), score and ranks, and come out next to each other.
// Ranks maps each retrieval branch that found the text to its 1-based rank.
type Hit struct {
	DocKind string
	DocID   string
	TextID  string
	Score   float64
	Ranks   map[string]int
}

// Response is one page of hits and the variant that produced it. Degraded is
// set when a branch failed and the hits come from the others.
type Response struct {
	Hits       []Hit
	Variant    Variant
	Degraded   bool
	NextCursor string
}

// ErrInvalidCursor reports a cursor this service did not issue.
var ErrInvalidCursor = errors.New("cursor inválido")

const defaultLimit = 20

// MaxLimit is the most hits one page returns; a larger Limit is clamped to it.
const MaxLimit = 100

// Service answers searches over indexed_text and the catalog tables.
type Service struct {
	pool  *pgxpool.Pool
	emb   embed.Embedder
	clock platform.Clock
}

// NewService wraps pool; emb vectorizes the queries of the dense variants and
// may be nil, which leaves them unavailable; clock decides which tenders are
// still open.
func NewService(pool *pgxpool.Pool, emb embed.Embedder, clock platform.Clock) *Service {
	return &Service{pool: pool, emb: emb, clock: clock}
}

// Search runs r with its variant and returns one page of hits. A dense
// variant without an embedding provider fails with embed.ErrUnavailable.
func (s *Service) Search(ctx context.Context, r Request) (Response, error) {
	if r.Corpus != CorpusTenders && r.Corpus != CorpusContracts {
		return Response{}, fmt.Errorf("search corpus %q: not supported", r.Corpus)
	}
	// The edge decides which laboratory variants a deployment exposes; here
	// only the corpus restricts them.
	variant, err := ParseVariant(string(r.Variant), Variants(r.Corpus, true))
	if err != nil {
		return Response{}, err
	}
	offset, err := decodeCursor(r.Cursor)
	if err != nil {
		return Response{}, err
	}
	limit := clampLimit(r.Limit)
	// One extra row tells whether another page exists.
	hits, err := s.run(ctx, r, variant, limit+1, offset)
	if err != nil {
		return Response{}, err
	}
	resp := Response{Hits: hits, Variant: variant}
	if len(hits) > limit {
		resp.Hits = hits[:limit]
		resp.NextCursor = nextCursor(offset + limit)
	}
	return resp, nil
}

func (s *Service) run(ctx context.Context, r Request, v Variant, limit, offset int) ([]Hit, error) {
	switch {
	case r.Corpus == CorpusTenders:
		return s.ftsTenders(ctx, r.Query, r.Filters, limit, offset)
	case v == VariantFTS:
		return s.ftsContracts(ctx, r.Query, limit, offset)
	default:
		return s.denseContracts(ctx, r.Query, v, limit, offset)
	}
}

// docKindContract is the document_text.doc_kind of a contract.
const docKindContract = "contract"

// rankedText is one text a branch kept, with its score; the position in the
// branch's list is its rank.
type rankedText struct {
	textID []byte
	score  float64
}

// expandContractsSQL turns ranked texts into the contracts that use them; the
// contracts of one text share its rank and come out next to each other.
const expandContractsSQL = `
SELECT d.doc_id, r.text_id, r.score, r.rank
FROM unnest($1::bytea[], $2::float8[]) WITH ORDINALITY AS r(text_id, score, rank)
JOIN document_text d ON d.text_id = r.text_id AND d.doc_kind = 'contract'
ORDER BY r.rank, d.doc_id
LIMIT $3 OFFSET $4`

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// expandContracts returns one page of the contracts of texts, ranked by
// branch v.
func expandContracts(ctx context.Context, q querier, texts []rankedText, v Variant, limit, offset int) ([]Hit, error) {
	ids := make([][]byte, len(texts))
	scores := make([]float64, len(texts))
	for i, t := range texts {
		ids[i], scores[i] = t.textID, t.score
	}
	rows, err := q.Query(ctx, expandContractsSQL, ids, scores, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("expand %d texts to contracts: %w", len(texts), err)
	}
	hits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Hit, error) {
		var h Hit
		var textID []byte
		var rank int
		if err := row.Scan(&h.DocID, &textID, &h.Score, &rank); err != nil {
			return Hit{}, err
		}
		h.DocKind, h.TextID, h.Ranks = docKindContract, hex.EncodeToString(textID), map[string]int{string(v): rank}
		return h, nil
	})
	if err != nil {
		return nil, fmt.Errorf("expand %d texts to contracts: %w", len(texts), err)
	}
	return hits, nil
}

// ftsContractTextsSQL ranks the texts that match the query and keeps, best
// first, the first $2 that belong to a contract: every text has at least one
// contract, so that many texts always fill the page. The ranking is sorted
// behind OFFSET 0, so the contract check runs on the best texts until $2 pass
// instead of on every match; on the lab corpus that check costs a random read
// per text (docs/measurements/T-011-textos.md).
const ftsContractTextsSQL = `
WITH q AS (
    SELECT websearch_to_tsquery('spanish', f_unaccent($1::text)) AS query
), ranked AS (
    SELECT it.text_id, ts_rank(it.tsv, q.query)::float8 AS score
    FROM q
    JOIN indexed_text it ON it.tsv @@ q.query
    ORDER BY score DESC, it.text_id
    OFFSET 0
)
SELECT text_id, score
FROM ranked r
WHERE EXISTS (SELECT 1 FROM document_text d WHERE d.text_id = r.text_id AND d.doc_kind = 'contract')
ORDER BY score DESC, text_id
LIMIT $2`

// ftsContracts runs the lexical branch over the texts of contracts.
func (s *Service) ftsContracts(ctx context.Context, query string, limit, offset int) ([]Hit, error) {
	rows, err := s.pool.Query(ctx, ftsContractTextsSQL, query, offset+limit)
	if err != nil {
		return nil, fmt.Errorf("fts search contracts: %w", err)
	}
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rankedText, error) {
		var t rankedText
		return t, row.Scan(&t.textID, &t.score)
	})
	if err != nil {
		return nil, fmt.Errorf("fts search contracts: %w", err)
	}
	return expandContracts(ctx, s.pool, texts, VariantFTS, limit, offset)
}

func clampLimit(n int) int {
	switch {
	case n <= 0:
		return defaultLimit
	case n > MaxLimit:
		return MaxLimit
	default:
		return n
	}
}

// maxOffset bounds how deep a cursor reaches, so the first 1,000 results are
// all a search pages through: a forged cursor with a huge offset would make
// the lexical branch over contracts check every match instead of stopping
// when the page is full (docs/measurements/T-011-textos.md).
const maxOffset = 1_000

// A cursor is the offset of the next page; it is opaque to callers so its
// form can change without breaking them.
func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

// nextCursor is the cursor of the page at offset, or none past maxOffset,
// which a cursor cannot reach.
func nextCursor(offset int) string {
	if offset > maxOffset {
		return ""
	}
	return encodeCursor(offset)
}

func decodeCursor(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, ErrInvalidCursor
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n <= 0 || n > maxOffset {
		return 0, ErrInvalidCursor
	}
	return n, nil
}
