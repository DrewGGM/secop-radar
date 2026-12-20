package ingest

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"time"

	"secop-radar/internal/socrata"
)

// textsCursor walks the dataset by keyset, never by $offset, which the daily
// rewrite of the source shifts under a long run: first the contracts with a
// date, from the watermark in date order, then the undated ones by id. The
// undated rows (2.050.159 of 5.727.227 on 2026-11-21, new contracts among
// them) have no date to resume from, so every run reads them all.
type textsCursor struct {
	dataset string
	size    int
	undated bool
	at      *time.Time
	tied    map[string]bool
	lastID  string
}

// query bounds the dated phase with >= rather than with "date > at OR (date =
// at AND id > last)": on 2026-11-21 the OR form took 95 s to the first byte
// and the plain bound under 2 s, and at most four contracts share a date, so
// reading them again costs nothing.
func (c *textsCursor) query() socrata.Query {
	q := socrata.Query{Dataset: c.dataset, Select: contractTextColumns, PageSize: c.size, Order: "ultima_actualizacion,id_contrato"}
	switch {
	case c.undated:
		q.Where, q.Order = "ultima_actualizacion IS NULL", "id_contrato"
		if c.lastID != "" {
			q.Where += " AND id_contrato > " + soqlString(c.lastID)
		}
	case c.at == nil:
		q.Where = "ultima_actualizacion IS NOT NULL"
	default:
		q.Where = "ultima_actualizacion >= '" + c.at.In(bogota).Format(sourceTimestamp) + "'"
	}
	return q
}

// next fetches one page and moves the cursor past it; done is true after the
// last page of the undated phase.
func (c *textsCursor) next(ctx context.Context, client *socrata.Client) (textPage, bool, error) {
	p := textPage{phase: "dated"}
	if c.undated {
		p.phase = "undated"
	}
	raw, err := firstPage(ctx, client, c.query())
	if err != nil {
		return p, false, err
	}
	if p.rows, err = textRows(raw); err == nil && !c.undated {
		p.rows, err = c.advanceDated(p.rows)
	}
	if err != nil {
		return p, false, fmt.Errorf("%s page: %w", p.phase, err)
	}
	if c.undated && len(p.rows) > 0 {
		c.lastID = p.rows[len(p.rows)-1].id
	}
	p.fetched = len(raw)
	done := c.undated && p.fetched < c.size
	c.undated = c.undated || p.fetched < c.size
	return p, done, nil
}

// firstPage takes only the first response of Pages: the next one is asked
// for with a new bound, not with an offset.
func firstPage(ctx context.Context, client *socrata.Client, q socrata.Query) ([]map[string]any, error) {
	for p, err := range client.Pages(ctx, q) {
		return p.Rows, err
	}
	return nil, nil
}

// advanceDated drops the rows already read at the boundary date and moves
// the bound to the date of the last row.
func (c *textsCursor) advanceDated(rows []textRow) ([]textRow, error) {
	fresh := make([]textRow, 0, len(rows))
	for _, r := range rows {
		if r.at == nil {
			return nil, fmt.Errorf("contract %s: undated row in the dated phase", r.id)
		}
		if c.at != nil && r.at.Equal(*c.at) && c.tied[r.id] {
			continue
		}
		if c.at == nil || !r.at.Equal(*c.at) {
			c.at, c.tied = r.at, map[string]bool{}
		}
		c.tied[r.id] = true
		fresh = append(fresh, r)
	}
	if len(fresh) == 0 && len(rows) == c.size {
		return nil, fmt.Errorf("more than %d contracts share ultima_actualizacion %s", c.size, c.at.Format(sourceTimestamp))
	}
	return fresh, nil
}

// soqlString quotes v as a SoQL string literal.
func soqlString(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// contractTextPages yields the contract texts page by page; an error is
// yielded once and ends the sequence.
func contractTextPages(ctx context.Context, client *socrata.Client, dataset string, since *time.Time, size int) iter.Seq2[textPage, error] {
	return func(yield func(textPage, error) bool) {
		c := &textsCursor{dataset: dataset, size: size, at: since, tied: map[string]bool{}}
		for {
			p, done, err := c.next(ctx, client)
			if err != nil {
				yield(p, fmt.Errorf("contract texts: %w", err))
				return
			}
			if !yield(p, nil) || done {
				return
			}
		}
	}
}

// prefetch reads one page ahead in its own goroutine, so the next request is
// in flight while the current page is written. When the consumer stops it
// cancels the reader and waits for it.
func prefetch(ctx context.Context, open func(context.Context) iter.Seq2[textPage, error]) iter.Seq2[textPage, error] {
	type item struct {
		p   textPage
		err error
	}
	return func(yield func(textPage, error) bool) {
		ctx, cancel := context.WithCancel(ctx)
		ch := make(chan item, 1)
		go func() {
			defer close(ch)
			for p, err := range open(ctx) {
				select {
				case ch <- item{p, err}:
				case <-ctx.Done():
					return
				}
			}
		}()
		defer func() {
			cancel()
			for range ch {
			}
		}()
		for it := range ch {
			if !yield(it.p, it.err) {
				return
			}
		}
	}
}
