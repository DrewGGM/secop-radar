package catalog

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SupplierKind tells a legal person, shown with its NIT and name, from a
// natural person, kept only as a pseudonym (ADR-0004).
type SupplierKind string

const (
	KindLegal   SupplierKind = "legal"
	KindNatural SupplierKind = "natural"
)

// Supplier is a contractor (architecture.md §6). SupplierID is the SECOP
// supplier code; DocKey is the NIT of a legal person or the pseudonym of a
// natural one. A nil field is stored as NULL on insert and keeps the stored
// value on update; a supplier without SupplierID is skipped.
type Supplier struct {
	SupplierID string
	Kind       SupplierKind
	DocKey     string
	Name       *string
	IsSME      *bool
	Department *string
}

// merge is the version of a supplier that results from seeing next after
// cur, and the rule upsertSuppliersSQL applies against the stored row: a
// supplier any source calls natural stays natural, keeps its first pseudonym
// and has no name, since denying by default is the side that cannot expose a
// person; otherwise the newest document wins and a missing field keeps the
// value already known.
func merge(cur, next Supplier) Supplier {
	if cur.Kind == KindNatural || next.Kind == KindNatural {
		out := next
		out.Kind, out.Name = KindNatural, nil
		if cur.Kind == KindNatural {
			out.DocKey = cur.DocKey
		}
		out.IsSME, out.Department = coalesce(next.IsSME, cur.IsSME), coalesce(next.Department, cur.Department)
		return out
	}
	next.Name = coalesce(next.Name, cur.Name)
	next.IsSME, next.Department = coalesce(next.IsSME, cur.IsSME), coalesce(next.Department, cur.Department)
	return next
}

func coalesce[T any](a, b *T) *T {
	if a != nil {
		return a
	}
	return b
}

// The merged values are spelled twice, in SET and in WHERE, so a row whose
// merge changes nothing is neither rewritten nor returned.
const upsertSuppliersSQL = `
INSERT INTO supplier AS s (supplier_id, kind, doc_key, name, is_sme, department)
SELECT id, kind, doc_key, CASE WHEN kind = 'natural' THEN NULL ELSE name END, is_sme, department
FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::bool[], $6::text[])
     AS n(id, kind, doc_key, name, is_sme, department)
ON CONFLICT (supplier_id) DO UPDATE SET
    kind = CASE WHEN s.kind = 'natural' THEN 'natural' ELSE EXCLUDED.kind END,
    doc_key = CASE WHEN s.kind = 'natural' THEN s.doc_key ELSE EXCLUDED.doc_key END,
    name = CASE WHEN 'natural' IN (s.kind, EXCLUDED.kind) THEN NULL ELSE COALESCE(EXCLUDED.name, s.name) END,
    is_sme = COALESCE(EXCLUDED.is_sme, s.is_sme),
    department = COALESCE(EXCLUDED.department, s.department)
WHERE (s.kind, s.doc_key, s.name, s.is_sme, s.department) IS DISTINCT FROM (
    CASE WHEN s.kind = 'natural' THEN 'natural' ELSE EXCLUDED.kind END,
    CASE WHEN s.kind = 'natural' THEN s.doc_key ELSE EXCLUDED.doc_key END,
    CASE WHEN 'natural' IN (s.kind, EXCLUDED.kind) THEN NULL ELSE COALESCE(EXCLUDED.name, s.name) END,
    COALESCE(EXCLUDED.is_sme, s.is_sme),
    COALESCE(EXCLUDED.department, s.department))
RETURNING xmax = 0`

// A supplier that turns natural loses its representatives (ADR-0004 §3): its
// links, the representative on its contracts and every representative left
// with no other supplier. The deleted links are still visible to the outer
// DELETE, hence the explicit exclusion. Only the few suppliers stored as
// legal persons before the upsert need it: run for every natural supplier of
// a page it took over a second per page on 2026-12-20. The rows found are
// locked until the upsert and the drop commit together.
const (
	storedLegalSQL = `SELECT supplier_id FROM supplier WHERE supplier_id = ANY($1::text[]) AND kind = 'legal'
FOR UPDATE`
	dropNaturalRepsSQL = `
WITH nat AS (SELECT unnest($1::text[]) AS supplier_id),
     gone AS (DELETE FROM supplier_rep sr USING nat WHERE sr.supplier_id = nat.supplier_id RETURNING sr.rep_id),
     unsigned AS (UPDATE contract c SET rep_id = NULL FROM nat
                  WHERE c.supplier_id = nat.supplier_id AND c.rep_id IS NOT NULL RETURNING c.contract_id)
DELETE FROM legal_rep r
WHERE r.rep_id IN (SELECT rep_id FROM gone)
  AND NOT EXISTS (SELECT 1 FROM supplier_rep x
                  WHERE x.rep_id = r.rep_id AND x.supplier_id NOT IN (SELECT supplier_id FROM nat))`
)

// UpsertSuppliers writes ss in one statement, merging each with the stored
// row as merge describes, and drops the representatives of those that turn
// natural, in one transaction: a supplier can never be left natural with a
// representative. A supplier repeated in ss is merged in order first and
// counted once.
func (s *Store) UpsertSuppliers(ctx context.Context, ss []Supplier) (UpsertStats, error) {
	ss = mergeByID(ss)
	if len(ss) == 0 {
		return UpsertStats{}, nil
	}
	ids := make([]string, len(ss))
	kinds := make([]string, len(ss))
	keys := make([]string, len(ss))
	names := make([]*string, len(ss))
	smes := make([]*bool, len(ss))
	departments := make([]*string, len(ss))
	for i, sp := range ss {
		ids[i], kinds[i], keys[i] = sp.SupplierID, string(sp.Kind), sp.DocKey
		names[i], smes[i], departments[i] = sp.Name, sp.IsSME, sp.Department
	}
	var inserted []bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		turned, err := storedLegal(ctx, tx, ss)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, upsertSuppliersSQL, ids, kinds, keys, names, smes, departments)
		if err != nil {
			return fmt.Errorf("upsert %d suppliers: %w", len(ss), err)
		}
		if inserted, err = pgx.CollectRows(rows, pgx.RowTo[bool]); err != nil {
			return fmt.Errorf("upsert %d suppliers: %w", len(ss), err)
		}
		return dropRepresentatives(ctx, tx, turned)
	})
	if err != nil {
		return UpsertStats{}, err
	}
	var st UpsertStats
	for _, ins := range inserted {
		if ins {
			st.Inserted++
		} else {
			st.Updated++
		}
	}
	st.Unchanged = len(ss) - st.Inserted - st.Updated
	return st, nil
}

func dropRepresentatives(ctx context.Context, tx pgx.Tx, turned []string) error {
	if len(turned) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, dropNaturalRepsSQL, turned); err != nil {
		return fmt.Errorf("drop representatives of %d suppliers turned natural: %w", len(turned), err)
	}
	return nil
}

// storedLegal returns the suppliers of ss that arrive as natural persons and
// are stored as legal ones: the upsert turns them natural.
func storedLegal(ctx context.Context, tx pgx.Tx, ss []Supplier) ([]string, error) {
	var natural []string
	for _, sp := range ss {
		if sp.Kind == KindNatural {
			natural = append(natural, sp.SupplierID)
		}
	}
	if len(natural) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, storedLegalSQL, natural)
	if err != nil {
		return nil, fmt.Errorf("find legal suppliers turning natural: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find legal suppliers turning natural: %w", err)
	}
	return ids, nil
}

// mergeByID folds repeated suppliers with merge, keeping the position of the
// first occurrence, and drops those without an id.
func mergeByID(ss []Supplier) []Supplier {
	at := make(map[string]int, len(ss))
	out := make([]Supplier, 0, len(ss))
	for _, sp := range ss {
		if sp.SupplierID == "" {
			continue
		}
		if i, ok := at[sp.SupplierID]; ok {
			out[i] = merge(out[i], sp)
			continue
		}
		at[sp.SupplierID] = len(out)
		out = append(out, sp)
	}
	return out
}

// AwardedSupplier says which supplier won a tender, as of the tender's
// version SourceUpdatedAt.
type AwardedSupplier struct {
	TenderID        string
	SupplierID      string
	SourceUpdatedAt *time.Time
}

// A link is written only onto the stored version it was read with, so a raw
// page older than the stored tender cannot bring back its old winner. A link
// never clears a winner: UpsertTenders drops it when a new version of the
// tender arrives, so a row without supplier columns at the stored version,
// such as one of a raw file written before they were allowlisted, cannot
// erase it (Q-41).
const linkAwardedSQL = `
UPDATE tender t SET awarded_supplier_id = l.supplier
FROM unnest($1::text[], $2::text[], $3::timestamptz[]) AS l(tender, supplier, updated)
WHERE t.tender_id = l.tender
  AND t.source_updated_at IS NOT DISTINCT FROM l.updated
  AND t.awarded_supplier_id IS DISTINCT FROM l.supplier`

// LinkAwardedSuppliers sets tender.awarded_supplier_id. The tenders and the
// suppliers they name must exist already; a tender repeated in links keeps
// its last link.
func (s *Store) LinkAwardedSuppliers(ctx context.Context, links []AwardedSupplier) error {
	links = lastByKey(links, func(l AwardedSupplier) string { return l.TenderID })
	if len(links) == 0 {
		return nil
	}
	tenders := make([]string, len(links))
	suppliers := make([]string, len(links))
	updated := make([]*time.Time, len(links))
	for i, l := range links {
		tenders[i], suppliers[i], updated[i] = l.TenderID, l.SupplierID, l.SourceUpdatedAt
	}
	if _, err := s.pool.Exec(ctx, linkAwardedSQL, tenders, suppliers, updated); err != nil {
		return fmt.Errorf("link %d awarded suppliers: %w", len(links), err)
	}
	return nil
}
