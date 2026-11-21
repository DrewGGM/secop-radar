package search

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/platform"
)

// Corpus is the kind of document a search returns.
type Corpus string

const (
	// CorpusTenders searches open tenders only (FR-6).
	CorpusTenders Corpus = "tenders"
	// CorpusContracts searches contracts; it is not served yet.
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
	clock platform.Clock
}

// NewService wraps pool; clock decides which tenders are still open.
func NewService(pool *pgxpool.Pool, clock platform.Clock) *Service {
	return &Service{pool: pool, clock: clock}
}

// Search runs r with its variant and returns one page of hits.
func (s *Service) Search(ctx context.Context, r Request) (Response, error) {
	variant, err := ParseVariant(string(r.Variant))
	if err != nil {
		return Response{}, err
	}
	if r.Corpus != CorpusTenders {
		return Response{}, fmt.Errorf("search corpus %q: not supported", r.Corpus)
	}
	offset, err := decodeCursor(r.Cursor)
	if err != nil {
		return Response{}, err
	}
	limit := clampLimit(r.Limit)
	// One extra row tells whether another page exists.
	hits, err := s.ftsTenders(ctx, r.Query, r.Filters, limit+1, offset)
	if err != nil {
		return Response{}, err
	}
	resp := Response{Hits: hits, Variant: variant}
	if len(hits) > limit {
		resp.Hits = hits[:limit]
		resp.NextCursor = encodeCursor(offset + limit)
	}
	return resp, nil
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

// A cursor is the offset of the next page; it is opaque to callers so its
// form can change without breaking them.
func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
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
	if err != nil || n <= 0 {
		return 0, ErrInvalidCursor
	}
	return n, nil
}
