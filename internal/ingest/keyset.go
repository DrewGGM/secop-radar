package ingest

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"time"

	"secop-radar/internal/socrata"
)

// keysetCols are the columns a full run of a dataset walks the source by:
// first the rows with dateCol, in date order from the run's since, then
// those without it, in idCol order. rowKey tells apart the rows that share a
// bound value; it is read from the API row before transform, so it may be a
// system column such as ":id", which transform then drops.
type keysetCols struct{ dateCol, idCol, rowKey string }

var keysets = map[Dataset]keysetCols{
	DatasetTenders:   {dateCol: "fecha_de_ultima_publicaci", idCol: "id_del_proceso", rowKey: ":id"},
	DatasetContracts: {dateCol: "ultima_actualizacion", idCol: "id_contrato", rowKey: "id_contrato"},
}

// fullPageSize is the page asked for in a run with every allowlisted column:
// on 2026-12-20 a thousand tenders took 2.2 MB of JSON, so 20,000 rows stay
// near 45 MB, well inside the client's 60 s per page (Q-13).
const fullPageSize = 20000

// keyset walks a dataset by keyset, never by $offset: on 2026-12-20 a page at
// offset 9,000,000 of the tenders took 38 s to the first byte and a page
// bounded by date 0.6 s, and the daily rewrite of the source shifts an
// offset under a long run. Each page asks for the rows from the last bound
// value read (>=, which stays fast where a row-value comparison does not)
// and drops the ones it already read at that value. A page cannot hold more
// rows sharing one value than fit in it; on 2026-12-20 the most were 40
// tenders and 5 contracts with the same date.
type keyset struct {
	cols    keysetCols
	query   socrata.Query
	undated bool
	bound   string
	tied    map[string]bool
}

func newKeyset(d Dataset, dataset string, since time.Time) *keyset {
	cols := keysets[d]
	sel := Allowlist(d)
	if !slices.Contains(sel, cols.rowKey) {
		sel = append(sel, cols.rowKey)
	}
	return &keyset{
		cols:  cols,
		query: socrata.Query{Dataset: dataset, Select: sel, PageSize: fullPageSize},
		bound: since.In(bogota).Format(sourceTimestamp),
		tied:  map[string]bool{},
	}
}

func (k *keyset) boundCol() string {
	if k.undated {
		return k.cols.idCol
	}
	return k.cols.dateCol
}

func (k *keyset) next() socrata.Query {
	q := k.query
	col := k.boundCol()
	q.Order = col
	if col != k.cols.rowKey {
		q.Order += "," + k.cols.rowKey
	}
	q.Where = k.cols.dateCol + " IS NOT NULL"
	if k.undated {
		q.Where = k.cols.dateCol + " IS NULL"
	}
	if k.bound != "" {
		q.Where += " AND " + col + " >= " + soqlString(k.bound)
	}
	return q
}

// advance drops the rows already read at the bound and moves the bound to
// the last row's value. After a short page of dated rows it turns to the
// undated ones; done is true after a short page of those.
func (k *keyset) advance(rows []map[string]any) (fresh []map[string]any, done bool, err error) {
	col := k.boundCol()
	fresh = make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		v, _ := row[col].(string)
		id, _ := row[k.cols.rowKey].(string)
		if v == "" || id == "" {
			return nil, false, fmt.Errorf("row without %s or %s in the %s order", col, k.cols.rowKey, col)
		}
		if v == k.bound && k.tied[id] {
			continue
		}
		if v != k.bound {
			k.bound, k.tied = v, map[string]bool{}
		}
		k.tied[id] = true
		fresh = append(fresh, row)
	}
	full := len(rows) == k.query.PageSize
	if full && len(fresh) == 0 {
		return nil, false, fmt.Errorf("more than %d rows share %s %s", k.query.PageSize, col, k.bound)
	}
	if !full {
		done = k.undated
		k.undated, k.bound, k.tied = true, "", map[string]bool{}
	}
	return fresh, done, nil
}

// keysetPages yields the rows of a full run, page by page, skipping a page
// with no row left to read. Offset numbers a page by the rows the source
// returned before it, so raw files keep the order of the walk.
func keysetPages(ctx context.Context, client *socrata.Client, k *keyset) iter.Seq2[socrata.Page, error] {
	return func(yield func(socrata.Page, error) bool) {
		offset := 0
		for {
			raw, err := firstPage(ctx, client, k.next())
			if err != nil {
				yield(socrata.Page{}, err)
				return
			}
			fresh, done, err := k.advance(raw)
			if err != nil {
				yield(socrata.Page{}, fmt.Errorf("page after %d rows: %w", offset, err))
				return
			}
			if len(fresh) > 0 && !yield(socrata.Page{Offset: offset, Rows: fresh}, nil) {
				return
			}
			if done {
				return
			}
			offset += len(raw)
		}
	}
}
