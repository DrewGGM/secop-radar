package catalog

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Contract is a signed contract (architecture.md §6). PortfolioID is the
// process it came from, the key that joins it to Tender.PortfolioID; RepID
// is the pseudonym of the legal representative who signed for a legal
// person, empty otherwise. Value keeps the source's decimal text, so numeric
// stores every digit (Q-14). Empty strings and nil pointers are stored as
// NULL.
type Contract struct {
	ContractID      string
	PortfolioID     string
	BuyerID         string
	SupplierID      string
	RepID           string
	Object          string
	Method          string
	Value           *string
	SignedAt        *time.Time
	UNSPSC          string
	URL             string
	SourceUpdatedAt *time.Time
}

// LegalRep is the representative of a legal person: the "rep" pseudonym of
// its document and its name (ADR-0004 §3).
type LegalRep struct {
	RepID string
	Name  string
}

// SupplierRep says that RepID signed for SupplierID on a contract of date
// SeenAt.
type SupplierRep struct {
	SupplierID, RepID string
	SeenAt            time.Time
}

// A version older than the stored one is left alone, as with tenders. The
// representative is kept only for a supplier stored as a legal person, so a
// row that calls legal a supplier already natural brings none (ADR-0004 §3).
const upsertContractsSQL = `
INSERT INTO contract (contract_id, portfolio_id, buyer_id, supplier_id, rep_id, object, method, value,
    signed_at, unspsc, url, source_updated_at, row_hash)
SELECT id, NULLIF(portfolio, ''), NULLIF(buyer, ''), NULLIF(supplier, ''),
       CASE WHEN s.kind = 'legal' THEN NULLIF(rep, '') END,
       NULLIF(object, ''), NULLIF(method, ''), value, signed_at, NULLIF(unspsc, ''), NULLIF(url, ''),
       source_updated_at, row_hash
FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[],
            $8::numeric[], $9::date[], $10::text[], $11::text[], $12::timestamptz[], $13::bytea[])
     AS c(id, portfolio, buyer, supplier, rep, object, method, value, signed_at, unspsc, url,
          source_updated_at, row_hash)
LEFT JOIN supplier s ON s.supplier_id = c.supplier
ON CONFLICT (contract_id) DO UPDATE SET
    portfolio_id = EXCLUDED.portfolio_id, buyer_id = EXCLUDED.buyer_id,
    supplier_id = EXCLUDED.supplier_id, rep_id = EXCLUDED.rep_id, object = EXCLUDED.object,
    method = EXCLUDED.method, value = EXCLUDED.value, signed_at = EXCLUDED.signed_at,
    unspsc = EXCLUDED.unspsc, url = EXCLUDED.url,
    source_updated_at = EXCLUDED.source_updated_at, row_hash = EXCLUDED.row_hash
WHERE contract.row_hash IS DISTINCT FROM EXCLUDED.row_hash
  AND (contract.source_updated_at IS NULL OR EXCLUDED.source_updated_at IS NULL
       OR EXCLUDED.source_updated_at >= contract.source_updated_at)
RETURNING xmax = 0`

type contractColumns struct {
	ids, portfolios, buyers, suppliers, reps, objects, methods, unspscs, urls []string
	values, signed                                                            []*string
	updated                                                                   []*time.Time
	hashes                                                                    [][]byte
}

func (c *contractColumns) add(k Contract) error {
	var signed *string
	if k.SignedAt != nil {
		d := k.SignedAt.Format(time.DateOnly)
		signed = &d
	}
	if k.SourceUpdatedAt != nil {
		u := k.SourceUpdatedAt.UTC()
		k.SourceUpdatedAt = &u
	}
	k.SignedAt = nil
	h, err := rowHash(struct {
		Contract
		Signed *string
	}{k, signed})
	if err != nil {
		return fmt.Errorf("hash contract %s: %w", k.ContractID, err)
	}
	c.ids = append(c.ids, k.ContractID)
	c.portfolios = append(c.portfolios, k.PortfolioID)
	c.buyers = append(c.buyers, k.BuyerID)
	c.suppliers = append(c.suppliers, k.SupplierID)
	c.reps = append(c.reps, k.RepID)
	c.objects = append(c.objects, k.Object)
	c.methods = append(c.methods, k.Method)
	c.values = append(c.values, k.Value)
	c.signed = append(c.signed, signed)
	c.unspscs = append(c.unspscs, k.UNSPSC)
	c.urls = append(c.urls, k.URL)
	c.updated = append(c.updated, k.SourceUpdatedAt)
	c.hashes = append(c.hashes, h)
	return nil
}

// UpsertContracts writes cs in one statement, with the rules of
// UpsertTenders: a stored contract is rewritten only when its content changed
// and the incoming version is not older. The buyers and suppliers cs names
// must exist already.
func (s *Store) UpsertContracts(ctx context.Context, cs []Contract) (UpsertStats, error) {
	cs = lastByKey(cs, func(k Contract) string { return k.ContractID })
	if len(cs) == 0 {
		return UpsertStats{}, nil
	}
	var c contractColumns
	for _, k := range cs {
		if err := c.add(k); err != nil {
			return UpsertStats{}, err
		}
	}
	rows, err := s.pool.Query(ctx, upsertContractsSQL, c.ids, c.portfolios, c.buyers, c.suppliers, c.reps,
		c.objects, c.methods, c.values, c.signed, c.unspscs, c.urls, c.updated, c.hashes)
	if err != nil {
		return UpsertStats{}, fmt.Errorf("upsert %d contracts: %w", len(cs), err)
	}
	inserted, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	if err != nil {
		return UpsertStats{}, fmt.Errorf("upsert %d contracts: %w", len(cs), err)
	}
	st := UpsertStats{}
	for _, ins := range inserted {
		if ins {
			st.Inserted++
		} else {
			st.Updated++
		}
	}
	st.Unchanged = len(cs) - st.Inserted - st.Updated
	return st, nil
}

const orphanContractsSQL = `
SELECT count(*) FROM unnest($1::text[]) AS p(portfolio)
WHERE p.portfolio = '' OR NOT EXISTS (SELECT 1 FROM tender t WHERE t.portfolio_id = p.portfolio)`

// CountOrphanContracts counts the contracts of cs, once each, whose process
// is not in the catalog: no stored tender has their PortfolioID.
func (s *Store) CountOrphanContracts(ctx context.Context, cs []Contract) (int, error) {
	cs = lastByKey(cs, func(k Contract) string { return k.ContractID })
	portfolios := make([]string, len(cs))
	for i, k := range cs {
		portfolios[i] = k.PortfolioID
	}
	var n int
	if err := s.pool.QueryRow(ctx, orphanContractsSQL, portfolios).Scan(&n); err != nil {
		return 0, fmt.Errorf("count orphan contracts: %w", err)
	}
	return n, nil
}

// A representative and its link are written only for a supplier stored as a
// legal person: one that any source calls natural keeps none (ADR-0004 §3).
const (
	upsertLegalRepsSQL = `
INSERT INTO legal_rep (rep_id, name)
SELECT DISTINCT ON (r.id) r.id, NULLIF(r.name, '')
FROM unnest($1::text[], $2::text[]) AS r(id, name)
JOIN unnest($3::text[], $4::text[]) AS l(supplier, rep) ON l.rep = r.id
JOIN supplier s ON s.supplier_id = l.supplier AND s.kind = 'legal'
ON CONFLICT (rep_id) DO UPDATE SET name = EXCLUDED.name
WHERE EXCLUDED.name IS NOT NULL AND legal_rep.name IS DISTINCT FROM EXCLUDED.name`
	upsertSupplierRepsSQL = `
INSERT INTO supplier_rep (supplier_id, rep_id, first_seen, last_seen)
SELECT l.supplier, l.rep, min(l.seen), max(l.seen)
FROM unnest($1::text[], $2::text[], $3::date[]) AS l(supplier, rep, seen)
JOIN supplier s ON s.supplier_id = l.supplier AND s.kind = 'legal'
JOIN legal_rep r ON r.rep_id = l.rep
GROUP BY l.supplier, l.rep
ON CONFLICT (supplier_id, rep_id) DO UPDATE SET
    first_seen = LEAST(supplier_rep.first_seen, EXCLUDED.first_seen),
    last_seen = GREATEST(supplier_rep.last_seen, EXCLUDED.last_seen)
WHERE EXCLUDED.first_seen < supplier_rep.first_seen OR EXCLUDED.last_seen > supplier_rep.last_seen`
	// The count comes from contract.rep_id, so it does not grow when a page
	// is loaded again. A pair whose contracts all lose their representative
	// keeps its count until the supplier appears in links again.
	recountSupplierRepsSQL = `
UPDATE supplier_rep sr SET contracts = n.contracts
FROM (SELECT x.supplier_id, x.rep_id, count(c.contract_id)::int AS contracts
      FROM supplier_rep x
      LEFT JOIN contract c ON c.supplier_id = x.supplier_id AND c.rep_id = x.rep_id
      WHERE x.supplier_id = ANY($1::text[])
      GROUP BY x.supplier_id, x.rep_id) AS n
WHERE sr.supplier_id = n.supplier_id AND sr.rep_id = n.rep_id AND sr.contracts <> n.contracts`
)

// UpsertLegalReps writes the representatives rs and the links that say for
// which supplier each one signed, in one transaction, and recounts the
// contracts of every pair of the suppliers in links. It runs after
// UpsertSuppliers and UpsertContracts of the same page. A representative is
// written only with a link to a supplier stored as a legal person.
func (s *Store) UpsertLegalReps(ctx context.Context, rs []LegalRep, links []SupplierRep) error {
	rs = lastByKey(rs, func(r LegalRep) string { return r.RepID })
	if len(links) == 0 {
		return nil
	}
	repIDs, names := make([]string, len(rs)), make([]string, len(rs))
	for i, r := range rs {
		repIDs[i], names[i] = r.RepID, r.Name
	}
	suppliers, reps, seen := make([]string, len(links)), make([]string, len(links)), make([]string, len(links))
	for i, l := range links {
		suppliers[i], reps[i], seen[i] = l.SupplierID, l.RepID, l.SeenAt.Format(time.DateOnly)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, upsertLegalRepsSQL, repIDs, names, suppliers, reps); err != nil {
			return fmt.Errorf("upsert %d legal representatives: %w", len(rs), err)
		}
		if _, err := tx.Exec(ctx, upsertSupplierRepsSQL, suppliers, reps, seen); err != nil {
			return fmt.Errorf("upsert %d supplier representatives: %w", len(links), err)
		}
		if _, err := tx.Exec(ctx, recountSupplierRepsSQL, suppliers); err != nil {
			return fmt.Errorf("recount supplier representatives: %w", err)
		}
		return nil
	})
}
