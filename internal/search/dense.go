package search

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"secop-radar/internal/embed"
)

// halfDims is the size of the rerank vector, emb_half (ADR-0003).
const halfDims = 256

// ErrModelMismatch reports indexed vectors of another model than the one that
// vectorized the query: their distances mean nothing (ADR-0003), so the
// search refuses to rank them.
var ErrModelMismatch = errors.New("indexed vectors come from another embedding model")

// denseSettings apply to the transaction of one dense search: the HNSW scan
// returns up to 400 candidates, and keeps scanning when the filter on
// contracts drops some of them, instead of returning fewer.
const denseSettings = `SET LOCAL hnsw.ef_search = 400; SET LOCAL hnsw.iterative_scan = relaxed_order`

// withContract keeps the texts of at least one contract.
const withContract = `
      AND EXISTS (SELECT 1 FROM document_text d WHERE d.text_id = it.text_id AND d.doc_kind = 'contract')`

// Each statement takes 400 candidates in its first stage and keeps 100 in its
// second (ADR-0003). Each first stage is materialized and sorted again,
// because an iterative scan in relaxed order may return its rows slightly out
// of order. A zero vector has no cosine (NaN), so it never ranks. The last
// column says whether every candidate carries the query's model.
const (
	denseSQL = `
WITH candidates AS MATERIALIZED (
    SELECT it.text_id, it.emb_half, it.model
    FROM indexed_text it
    WHERE it.emb_bin IS NOT NULL` + withContract + `
    ORDER BY it.emb_bin <~> $1::bit(1024)
    LIMIT 400
)
SELECT text_id, (1 - (emb_half <=> $2::text::halfvec))::float8 AS score, bool_and(model = $3::text) OVER ()
FROM candidates
WHERE (emb_half <=> $2::text::halfvec) <> 'NaN'::float8
ORDER BY score DESC, text_id
LIMIT 100`

	denseBinOnlySQL = `
WITH candidates AS MATERIALIZED (
    SELECT it.text_id, it.emb_bin <~> $1::bit(1024) AS distance, it.model
    FROM indexed_text it
    WHERE it.emb_bin IS NOT NULL` + withContract + `
    ORDER BY it.emb_bin <~> $1::bit(1024)
    LIMIT 400
)
SELECT text_id, (1 - distance / 1024)::float8, bool_and(model = $2::text) OVER ()
FROM candidates
ORDER BY distance, text_id
LIMIT 100`

	denseHalfHNSWSQL = `
WITH candidates AS MATERIALIZED (
    SELECT it.text_id, it.emb_half <=> $1::text::halfvec AS distance, it.model
    FROM indexed_text it
    WHERE it.emb_half IS NOT NULL` + withContract + `
    ORDER BY it.emb_half <=> $1::text::halfvec
    LIMIT 400
)
SELECT text_id, (1 - distance)::float8, bool_and(model = $2::text) OVER ()
FROM candidates
WHERE distance <> 'NaN'::float8
ORDER BY distance, text_id
LIMIT 100`
)

// denseContracts vectorizes the query and runs the dense variant v over the
// texts of contracts; the 100 texts it keeps are expanded to their contracts.
func (s *Service) denseContracts(ctx context.Context, query string, v Variant, limit, offset int) ([]Hit, error) {
	if s.emb == nil {
		return nil, fmt.Errorf("dense search: no provider configured: %w", embed.ErrUnavailable)
	}
	vs, _, err := s.emb.Embed(ctx, []string{NormalizeText(query)}, embed.KindQuery)
	if err != nil {
		return nil, fmt.Errorf("dense search: embed query: %w", err)
	}
	sql, args := denseStatement(v, vs[0], s.emb.Model())
	var hits []Hit
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, denseSettings); err != nil {
			return err
		}
		texts, err := rankTexts(ctx, tx, sql, args)
		if err != nil {
			return err
		}
		hits, err = expandContracts(ctx, tx, texts, v, limit, offset)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("dense search contracts: %w", err)
	}
	return hits, nil
}

// denseStatement returns the statement of v and its arguments: the query's
// signs, its leading 256 dimensions as a halfvec literal, and its model.
func denseStatement(v Variant, full []float32, model string) (string, []any) {
	bits := pgtype.Bits{Bytes: embed.Binarize(full), Len: int32(len(full)), Valid: true} //nolint:gosec // the provider checks the length is 1,024
	half := halfvecLiteral(embed.Truncate(full, halfDims))
	switch v {
	case VariantDenseBinOnly:
		return denseBinOnlySQL, []any{bits, model}
	case VariantDenseHalfHNSW:
		return denseHalfHNSWSQL, []any{half, model}
	default:
		return denseSQL, []any{bits, half, model}
	}
}

// halfvecLiteral writes v in the text form pgvector reads, [x,y,...].
func halfvecLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// rankTexts reads the texts a dense first and second stage kept, best first,
// and refuses them if any candidate was vectorized by another model.
func rankTexts(ctx context.Context, tx pgx.Tx, sql string, args []any) ([]rankedText, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	sameModel := true
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rankedText, error) {
		var t rankedText
		var same bool
		err := row.Scan(&t.textID, &t.score, &same)
		sameModel = sameModel && same
		return t, err
	})
	if err != nil {
		return nil, err
	}
	if !sameModel {
		return nil, ErrModelMismatch
	}
	return texts, nil
}
