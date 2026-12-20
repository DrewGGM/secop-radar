package search

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"secop-radar/internal/embed"
)

// Keyset pagination over the primary key: each batch starts where the last
// one ended, so a run over millions of texts reads each row once.
const missingVectorsSQL = `
SELECT text_id, body
FROM indexed_text
WHERE text_id > $1 AND emb_bin IS NULL
ORDER BY text_id
LIMIT $2`

const storeVectorsSQL = `
UPDATE indexed_text it
SET emb_bin = v.bin, emb_half = v.half::halfvec, model = $4
FROM unnest($1::bytea[], $2::bit(1024)[], $3::text[]) AS v(text_id, bin, half)
WHERE it.text_id = v.text_id`

// dumpHeader opens every full-vector dump, and dumpRecord is the size of
// each record after it.
const (
	dumpHeader = "radarf16"
	dumpRecord = 32 + 2*1024
)

// progressEvery is how many batches pass between two progress lines.
const progressEvery = 100

// EmbedMissing vectorizes, batch texts at a time (batch > 0), every indexed
// text without a vector, and stores its signs (emb_bin), its leading 256
// dimensions (emb_half) and the model (ADR-0003). It returns how many texts
// it vectorized. A run that stops keeps what it stored, and the next one
// starts with the texts still missing.
//
// A non-empty dumpFull appends the full vectors to that file: the 8 bytes of
// dumpHeader, then one record per text, the 32 bytes of text_id followed by
// 1,024 half-precision components, little endian (embed.HalfBytes). A record
// is written before its batch is stored, so a resumed run may repeat a text;
// readers keep its last record. A record cut short by a failed write is
// dropped when the file is opened again, so the records that follow stay
// aligned; a file without the header is refused, not overwritten.
func (ix *Indexer) EmbedMissing(ctx context.Context, emb embed.Embedder, batch int, dumpFull string) (int, error) {
	dump, closeDump, err := openDump(dumpFull)
	if err != nil {
		return 0, err
	}
	n, err := ix.embedBatches(ctx, emb, batch, dump)
	return n, errors.Join(err, closeDump())
}

func (ix *Indexer) embedBatches(ctx context.Context, emb embed.Embedder, batch int, dump io.Writer) (int, error) {
	embedded := 0
	after := []byte{}
	for batches := 1; ; batches++ {
		ids, bodies, err := ix.missingVectors(ctx, after, batch)
		if err != nil || len(ids) == 0 {
			return embedded, err
		}
		vs, _, err := emb.Embed(ctx, bodies, embed.KindDocument)
		if err != nil {
			return embedded, fmt.Errorf("embed %d texts: %w", len(ids), err)
		}
		if err := writeDump(dump, ids, vs); err != nil {
			return embedded, err
		}
		if err := ix.storeVectors(ctx, ids, vs, emb.Model()); err != nil {
			return embedded, err
		}
		embedded += len(ids)
		after = ids[len(ids)-1]
		if batches%progressEvery == 0 {
			slog.InfoContext(ctx, "embed progress", slog.Int("texts", embedded))
		}
	}
}

func (ix *Indexer) missingVectors(ctx context.Context, after []byte, batch int) ([][]byte, []string, error) {
	rows, err := ix.pool.Query(ctx, missingVectorsSQL, after, batch)
	if err != nil {
		return nil, nil, fmt.Errorf("read texts without vectors: %w", err)
	}
	var ids [][]byte
	var bodies []string
	var id []byte
	var body string
	_, err = pgx.ForEachRow(rows, []any{&id, &body}, func() error {
		ids, bodies = append(ids, bytes.Clone(id)), append(bodies, body)
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read texts without vectors: %w", err)
	}
	return ids, bodies, nil
}

func (ix *Indexer) storeVectors(ctx context.Context, ids [][]byte, vs [][]float32, model string) error {
	bins := make([]pgtype.Bits, len(vs))
	halves := make([]string, len(vs))
	for i, v := range vs {
		bins[i] = pgtype.Bits{Bytes: embed.Binarize(v), Len: int32(len(v)), Valid: true} //nolint:gosec // the provider checks the length is 1,024
		halves[i] = halfvecLiteral(embed.Truncate(v, halfDims))
	}
	if _, err := ix.pool.Exec(ctx, storeVectorsSQL, ids, bins, halves, model); err != nil {
		return fmt.Errorf("store %d vectors: %w", len(ids), err)
	}
	return nil
}

// openDump opens path readable by its owner only: a new file gets the
// header, and a dump of an earlier run loses a trailing partial record and
// is written after its last whole one. An empty path writes nothing. The file
// is not opened in append mode, which on Windows cannot truncate.
func openDump(path string) (io.Writer, func() error, error) {
	if path == "" {
		return io.Discard, func() error { return nil }, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // the operator chooses where the lab dump goes
	if err != nil {
		return nil, nil, fmt.Errorf("open vector dump: %w", err)
	}
	if err := seekLastRecord(f); err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	return f, f.Close, nil
}

func writeDump(w io.Writer, ids [][]byte, vs [][]float32) error {
	for i, v := range vs {
		if _, err := w.Write(slices.Concat(ids[i], embed.HalfBytes(v))); err != nil {
			return fmt.Errorf("write vector dump: %w", err)
		}
	}
	return nil
}

func seekLastRecord(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("open vector dump: %w", err)
	}
	if info.Size() == 0 {
		if _, err := f.WriteString(dumpHeader); err != nil {
			return fmt.Errorf("write vector dump header: %w", err)
		}
		return nil
	}
	head := make([]byte, len(dumpHeader))
	if _, err := f.ReadAt(head, 0); err != nil || string(head) != dumpHeader {
		return errors.New("open vector dump: the file exists and is not a vector dump; choose a new path")
	}
	whole := info.Size() - (info.Size()-int64(len(dumpHeader)))%dumpRecord
	if err := f.Truncate(whole); err != nil {
		return fmt.Errorf("drop the partial record of the vector dump: %w", err)
	}
	if _, err := f.Seek(whole, io.SeekStart); err != nil {
		return fmt.Errorf("open vector dump: %w", err)
	}
	return nil
}
