package search

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// docKindTender is the document_text.doc_kind of a tender.
const docKindTender = "tender"

// syncPage bounds the tenders read and written per transaction.
const syncPage = 1000

// Keyset pagination keeps every page as cheap as the first.
const tendersPageSQL = `
SELECT tender_id, coalesce(title, ''), coalesce(description, '')
FROM tender
WHERE tender_id > $1
ORDER BY tender_id
LIMIT $2`

const insertTextsSQL = `
INSERT INTO indexed_text (text_id, body)
SELECT * FROM unnest($1::bytea[], $2::text[])
ON CONFLICT (text_id) DO NOTHING`

// Only a new link or one whose text changed counts as written, so a second
// Sync over the same tenders reports zero.
const linkDocumentsSQL = `
INSERT INTO document_text (doc_kind, doc_id, text_id)
SELECT 'tender', * FROM unnest($1::text[], $2::bytea[])
ON CONFLICT (doc_kind, doc_id) DO UPDATE SET text_id = EXCLUDED.text_id
WHERE document_text.text_id <> EXCLUDED.text_id`

// Indexer keeps indexed_text and document_text in step with the catalog.
type Indexer struct {
	pool *pgxpool.Pool
}

// NewIndexer wraps pool; it does not connect.
func NewIndexer(pool *pgxpool.Pool) *Indexer {
	return &Indexer{pool: pool}
}

// pageTexts holds one page of tenders column by column, the shape unnest
// needs; texts holds each distinct text once.
type pageTexts struct {
	docIDs, bodies []string
	docTexts       [][]byte
	textIDs        [][]byte
	seen           map[string]bool
}

func (p *pageTexts) add(tenderID, title, description string) {
	body := tenderText(title, description)
	if body == "" {
		return
	}
	id := TextID(body)
	p.docIDs = append(p.docIDs, tenderID)
	p.docTexts = append(p.docTexts, id)
	if !p.seen[body] {
		p.seen[body] = true
		p.textIDs = append(p.textIDs, id)
		p.bodies = append(p.bodies, body)
	}
}

// tenderText is the normalized title followed by the normalized description.
// Many tenders repeat the title as the description; the repetition is dropped
// so it does not double every term's weight.
func tenderText(title, description string) string {
	t, d := NormalizeText(title), NormalizeText(description)
	switch {
	case d == "" || d == t:
		return t
	case t == "":
		return d
	default:
		return t + " " + d
	}
}

// Sync indexes the title and description of every tender: each distinct
// normalized text is stored once in indexed_text and every tender is linked to
// its text in document_text. A tender with neither title nor description is
// not indexed. It returns how many links it created or changed, and running it
// again over unchanged tenders writes nothing.
func (ix *Indexer) Sync(ctx context.Context) (int, error) {
	written := 0
	after := ""
	for {
		page, last, err := ix.readPage(ctx, after)
		if err != nil {
			return written, err
		}
		if last == "" {
			return written, nil
		}
		n, err := ix.writePage(ctx, page)
		if err != nil {
			return written, err
		}
		written += n
		after = last
	}
}

// readPage returns the texts of the tenders after the given id and the last id
// read, empty when there are none.
func (ix *Indexer) readPage(ctx context.Context, after string) (*pageTexts, string, error) {
	rows, err := ix.pool.Query(ctx, tendersPageSQL, after, syncPage)
	if err != nil {
		return nil, "", fmt.Errorf("read tenders after %q: %w", after, err)
	}
	page := &pageTexts{seen: map[string]bool{}}
	last := ""
	var id, title, description string
	_, err = pgx.ForEachRow(rows, []any{&id, &title, &description}, func() error {
		page.add(id, title, description)
		last = id
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("read tenders after %q: %w", after, err)
	}
	return page, last, nil
}

// writePage stores the page's texts and links in one transaction, so a link
// never points at a text that was not written.
func (ix *Indexer) writePage(ctx context.Context, p *pageTexts) (int, error) {
	if len(p.docIDs) == 0 {
		return 0, nil
	}
	var linked int
	err := pgx.BeginFunc(ctx, ix.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, insertTextsSQL, p.textIDs, p.bodies); err != nil {
			return fmt.Errorf("insert %d texts: %w", len(p.textIDs), err)
		}
		tag, err := tx.Exec(ctx, linkDocumentsSQL, p.docIDs, p.docTexts)
		if err != nil {
			return fmt.Errorf("link %d tenders: %w", len(p.docIDs), err)
		}
		linked = int(tag.RowsAffected())
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("index tenders %s..%s: %w", p.docIDs[0], p.docIDs[len(p.docIDs)-1], err)
	}
	return linked, nil
}
