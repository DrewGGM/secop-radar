package search

import (
	"context"
	"encoding/hex"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ftsTendersSQL matches the query against indexed_text, expands each text to
// the open tenders that use it and applies the filters. The query goes through
// websearch_to_tsquery, which accepts any input without a syntax error, and
// through the same f_unaccent as the indexed body. A tender is open when its
// bids are due after $2, the clock's now (prd.md, glosario); one without a due
// date is never open. dense_rank gives every tender that shares a text the
// text's rank, and ordering by text_id keeps them together.
const ftsTendersSQL = `
WITH q AS (
    SELECT websearch_to_tsquery('spanish', f_unaccent($1::text)) AS query
), matched AS (
    SELECT d.doc_id, it.text_id, ts_rank(it.tsv, q.query)::float8 AS score
    FROM q
    JOIN indexed_text it ON it.tsv @@ q.query
    JOIN document_text d ON d.text_id = it.text_id AND d.doc_kind = 'tender'
    JOIN tender t ON t.tender_id = d.doc_id
    LEFT JOIN buyer b ON b.buyer_id = t.buyer_id
    WHERE t.bids_due_at > $2::timestamptz
      AND ($3::text = '' OR f_unaccent(lower(b.department)) = f_unaccent(lower($3::text)))
      AND ($4::text = '' OR t.method = $4::text)
      AND ($5::text = '' OR t.unspsc = $5::text)
      AND ($6::float8 IS NULL OR t.base_price >= $6::float8)
      AND ($7::float8 IS NULL OR t.base_price <= $7::float8)
      AND ($8::timestamptz IS NULL OR t.bids_due_at <= $8::timestamptz)
)
SELECT doc_id, text_id, score, dense_rank() OVER (ORDER BY score DESC, text_id) AS rank
FROM matched
ORDER BY score DESC, text_id, doc_id
LIMIT $9 OFFSET $10`

// ftsTenders runs the lexical branch over open tenders.
func (s *Service) ftsTenders(ctx context.Context, query string, f Filters, limit, offset int) ([]Hit, error) {
	rows, err := s.pool.Query(ctx, ftsTendersSQL, query, s.clock.Now(), f.Department, f.Method, f.UNSPSC,
		f.ValueMin, f.ValueMax, f.DueBefore, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("fts search tenders: %w", err)
	}
	hits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Hit, error) {
		var docID string
		var textID []byte
		var score float64
		var rank int
		if err := row.Scan(&docID, &textID, &score, &rank); err != nil {
			return Hit{}, err
		}
		return Hit{
			DocKind: docKindTender,
			DocID:   docID,
			TextID:  hex.EncodeToString(textID),
			Score:   score,
			Ranks:   map[string]int{string(VariantFTS): rank},
		}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("fts search tenders: %w", err)
	}
	return hits, nil
}
