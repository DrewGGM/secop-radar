// Package catalog owns the domain tables (buyer, tender and, in later tasks,
// supplier, contract and bid) and their idempotent writes.
package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store reads and writes the catalog tables.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore wraps pool; it does not connect.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Pool exposes the connection pool to ingest, which owns ingest_run and the
// per-dataset lock and reaches them through the same pool as the catalog.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Buyer is a public entity that publishes tenders. Empty strings are stored
// as NULL.
type Buyer struct {
	BuyerID    string
	NIT        string
	Name       string
	Department string
	City       string
	Level      string
}

// Tender is a procurement process (architecture.md §6). Empty strings and nil
// pointers are stored as NULL.
type Tender struct {
	TenderID        string
	PortfolioID     string
	BuyerID         string
	Title           string
	Description     string
	Method          string
	BasePrice       *float64
	PublishedAt     *time.Time
	BidsDueAt       *time.Time
	UNSPSC          string
	UniqueBidders   *int
	Awarded         *bool
	URL             string
	SourceUpdatedAt *time.Time
}

// UpsertStats counts what an Upsert did with each distinct record it received.
type UpsertStats struct {
	Inserted  int
	Updated   int
	Unchanged int
}

// The WHERE on DO UPDATE is what makes a repeated page free: a row whose
// hash did not change is neither rewritten nor returned.
const upsertBuyersSQL = `
INSERT INTO buyer (buyer_id, nit, name, department, city, level, row_hash)
SELECT id, NULLIF(nit, ''), NULLIF(name, ''), NULLIF(department, ''), NULLIF(city, ''),
       NULLIF(level, ''), row_hash
FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::bytea[])
     AS b(id, nit, name, department, city, level, row_hash)
ON CONFLICT (buyer_id) DO UPDATE SET
    nit = EXCLUDED.nit, name = EXCLUDED.name, department = EXCLUDED.department,
    city = EXCLUDED.city, level = EXCLUDED.level, row_hash = EXCLUDED.row_hash
WHERE buyer.row_hash IS DISTINCT FROM EXCLUDED.row_hash`

// xmax is zero only on a freshly inserted row, which tells inserts from
// updates without a second query. A version older than the stored one is left
// alone, so loading raw directories out of order cannot bring a tender back
// to stale values. A new version drops the awarded supplier of the old one;
// LinkAwardedSuppliers sets the new version's, if it names one.
const upsertTendersSQL = `
INSERT INTO tender (tender_id, portfolio_id, buyer_id, title, description, method, base_price,
    published_at, bids_due_at, unspsc, unique_bidders, awarded, url, source_updated_at, row_hash)
SELECT id, NULLIF(portfolio, ''), NULLIF(buyer, ''), NULLIF(title, ''), NULLIF(description, ''),
       NULLIF(method, ''), base_price, published_at, bids_due_at, NULLIF(unspsc, ''),
       unique_bidders, awarded, NULLIF(url, ''), source_updated_at, row_hash
FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[],
            $7::float8[], $8::timestamptz[], $9::timestamptz[], $10::text[], $11::int8[],
            $12::bool[], $13::text[], $14::timestamptz[], $15::bytea[])
     AS t(id, portfolio, buyer, title, description, method, base_price, published_at,
          bids_due_at, unspsc, unique_bidders, awarded, url, source_updated_at, row_hash)
ON CONFLICT (tender_id) DO UPDATE SET
    portfolio_id = EXCLUDED.portfolio_id, buyer_id = EXCLUDED.buyer_id, title = EXCLUDED.title,
    description = EXCLUDED.description, method = EXCLUDED.method,
    base_price = EXCLUDED.base_price, published_at = EXCLUDED.published_at,
    bids_due_at = EXCLUDED.bids_due_at, unspsc = EXCLUDED.unspsc,
    unique_bidders = EXCLUDED.unique_bidders, awarded = EXCLUDED.awarded, url = EXCLUDED.url,
    source_updated_at = EXCLUDED.source_updated_at, row_hash = EXCLUDED.row_hash,
    awarded_supplier_id = CASE WHEN EXCLUDED.source_updated_at IS DISTINCT FROM tender.source_updated_at
                               THEN NULL ELSE tender.awarded_supplier_id END
WHERE tender.row_hash IS DISTINCT FROM EXCLUDED.row_hash
  AND (tender.source_updated_at IS NULL OR EXCLUDED.source_updated_at IS NULL
       OR EXCLUDED.source_updated_at >= tender.source_updated_at)
RETURNING xmax = 0`

// UpsertBuyers writes bs in one statement. A buyer repeated in bs keeps its
// last version, because PostgreSQL rejects updating one row twice in a
// statement.
func (s *Store) UpsertBuyers(ctx context.Context, bs []Buyer) error {
	bs = lastByKey(bs, func(b Buyer) string { return b.BuyerID })
	if len(bs) == 0 {
		return nil
	}
	cols := make([][]string, 6)
	hashes := make([][]byte, 0, len(bs))
	for _, b := range bs {
		for i, v := range []string{b.BuyerID, b.NIT, b.Name, b.Department, b.City, b.Level} {
			cols[i] = append(cols[i], v)
		}
		h, err := rowHash(b)
		if err != nil {
			return fmt.Errorf("hash buyer %s: %w", b.BuyerID, err)
		}
		hashes = append(hashes, h)
	}
	if _, err := s.pool.Exec(ctx, upsertBuyersSQL, cols[0], cols[1], cols[2], cols[3], cols[4], cols[5], hashes); err != nil {
		return fmt.Errorf("upsert %d buyers: %w", len(bs), err)
	}
	return nil
}

// tenderColumns holds ts column by column, the shape unnest needs.
type tenderColumns struct {
	ids, portfolios, buyers, titles, descriptions, methods, unspscs, urls []string
	prices                                                                []*float64
	published, due, updated                                               []*time.Time
	bidders                                                               []*int64
	awarded                                                               []*bool
	hashes                                                                [][]byte
}

func (c *tenderColumns) add(t Tender) error {
	h, err := rowHash(normalized(t))
	if err != nil {
		return fmt.Errorf("hash tender %s: %w", t.TenderID, err)
	}
	c.ids = append(c.ids, t.TenderID)
	c.portfolios = append(c.portfolios, t.PortfolioID)
	c.buyers = append(c.buyers, t.BuyerID)
	c.titles = append(c.titles, t.Title)
	c.descriptions = append(c.descriptions, t.Description)
	c.methods = append(c.methods, t.Method)
	c.prices = append(c.prices, t.BasePrice)
	c.published = append(c.published, t.PublishedAt)
	c.due = append(c.due, t.BidsDueAt)
	c.unspscs = append(c.unspscs, t.UNSPSC)
	var bidders *int64
	if t.UniqueBidders != nil {
		n := int64(*t.UniqueBidders)
		bidders = &n
	}
	c.bidders = append(c.bidders, bidders)
	c.awarded = append(c.awarded, t.Awarded)
	c.urls = append(c.urls, t.URL)
	c.updated = append(c.updated, t.SourceUpdatedAt)
	c.hashes = append(c.hashes, h)
	return nil
}

// UpsertTenders writes ts in one statement and rewrites a stored tender only
// when its content changed and the incoming version is not older than the
// stored one; an older version counts as Unchanged. Buyers referenced by ts
// must exist already. A tender repeated in ts keeps its last version and is
// counted once.
func (s *Store) UpsertTenders(ctx context.Context, ts []Tender) (UpsertStats, error) {
	ts = lastByKey(ts, func(t Tender) string { return t.TenderID })
	if len(ts) == 0 {
		return UpsertStats{}, nil
	}
	var c tenderColumns
	for _, t := range ts {
		if err := c.add(t); err != nil {
			return UpsertStats{}, err
		}
	}
	rows, err := s.pool.Query(ctx, upsertTendersSQL, c.ids, c.portfolios, c.buyers, c.titles,
		c.descriptions, c.methods, c.prices, c.published, c.due, c.unspscs, c.bidders, c.awarded,
		c.urls, c.updated, c.hashes)
	if err != nil {
		return UpsertStats{}, fmt.Errorf("upsert %d tenders: %w", len(ts), err)
	}
	inserted, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	if err != nil {
		return UpsertStats{}, fmt.Errorf("upsert %d tenders: %w", len(ts), err)
	}
	var st UpsertStats
	for _, ins := range inserted {
		if ins {
			st.Inserted++
		} else {
			st.Updated++
		}
	}
	st.Unchanged = len(ts) - st.Inserted - st.Updated
	return st, nil
}

// normalized puts every instant in UTC so the same moment always hashes the
// same, whatever zone the caller parsed it in.
func normalized(t Tender) Tender {
	for _, p := range []**time.Time{&t.PublishedAt, &t.BidsDueAt, &t.SourceUpdatedAt} {
		if *p != nil {
			u := (*p).UTC()
			*p = &u
		}
	}
	return t
}

// rowHash is the SHA-256 of the record's JSON encoding, which is stable for a
// struct: fields always come out in declaration order.
func rowHash(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// lastByKey drops repeated keys, keeping the position of the first occurrence
// and the value of the last one.
func lastByKey[T any](items []T, key func(T) string) []T {
	at := make(map[string]int, len(items))
	out := make([]T, 0, len(items))
	for _, it := range items {
		k := key(it)
		if i, ok := at[k]; ok {
			out[i] = it
			continue
		}
		at[k] = len(out)
		out = append(out, it)
	}
	return out
}
