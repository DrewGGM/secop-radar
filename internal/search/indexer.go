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
SELECT $1::text, * FROM unnest($2::text[], $3::bytea[])
ON CONFLICT (doc_kind, doc_id) DO UPDATE SET text_id = EXCLUDED.text_id
WHERE document_text.text_id <> EXCLUDED.text_id`

// A tender whose title and description were emptied keeps no link, so the
// search stops finding it by the text it no longer has.
const unlinkDocumentsSQL = `
DELETE FROM document_text
WHERE doc_kind = $1 AND doc_id = ANY($2::text[])`

// Indexer keeps indexed_text and document_text in step with the catalog.
type Indexer struct {
	pool *pgxpool.Pool
}

// NewIndexer wraps pool; it does not connect.
func NewIndexer(pool *pgxpool.Pool) *Indexer {
	return &Indexer{pool: pool}
}

// pageTexts holds one page of tenders column by column, the shape unnest
// needs; texts holds each distinct text once, and emptyIDs the tenders with
// no text at all.
type pageTexts struct {
	docIDs, bodies []string
	docTexts       [][]byte
	textIDs        [][]byte
	emptyIDs       []string
	seen           map[string]bool
}

func (p *pageTexts) add(tenderID, title, description string) {
	body := tenderText(title, description)
	if body == "" {
		p.emptyIDs = append(p.emptyIDs, tenderID)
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
// not indexed, and loses the link it had. It returns how many links it
// created, changed or removed, and running it again over unchanged tenders
// writes nothing.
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
			return written, fmt.Errorf("index tenders after %q: %w", after, err)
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

// writePage stores the page's texts and links, and removes the links of its
// tenders without text, in one transaction, so a link never points at a text
// that was not written.
func (ix *Indexer) writePage(ctx context.Context, p *pageTexts) (int, error) {
	var written int
	err := pgx.BeginFunc(ctx, ix.pool, func(tx pgx.Tx) error {
		linked, err := link(ctx, tx, p)
		if err != nil {
			return err
		}
		unlinked, err := unlink(ctx, tx, p.emptyIDs)
		if err != nil {
			return err
		}
		written = linked + unlinked
		return nil
	})
	if err != nil {
		return 0, err
	}
	return written, nil
}

// link writes the page's texts and points each tender at its own.
func link(ctx context.Context, tx pgx.Tx, p *pageTexts) (int, error) {
	if len(p.docIDs) == 0 {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, insertTextsSQL, p.textIDs, p.bodies); err != nil {
		return 0, fmt.Errorf("insert %d texts: %w", len(p.textIDs), err)
	}
	tag, err := tx.Exec(ctx, linkDocumentsSQL, docKindTender, p.docIDs, p.docTexts)
	if err != nil {
		return 0, fmt.Errorf("link %d tenders: %w", len(p.docIDs), err)
	}
	return int(tag.RowsAffected()), nil
}

func unlink(ctx context.Context, tx pgx.Tx, docIDs []string) (int, error) {
	if len(docIDs) == 0 {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, unlinkDocumentsSQL, docKindTender, docIDs)
	if err != nil {
		return 0, fmt.Errorf("unlink %d tenders without text: %w", len(docIDs), err)
	}
	return int(tag.RowsAffected()), nil
}
