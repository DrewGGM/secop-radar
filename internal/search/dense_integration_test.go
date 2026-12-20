//go:build integration

package search

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"secop-radar/internal/embed"
	"secop-radar/internal/platform"
)

// fakeEmbedder answers each text with the vector the test gave it, and fails
// on call failAt when it is not zero.
type fakeEmbedder struct {
	model   string
	vectors map[string][]float32
	calls   int
	failAt  int
}

func (f *fakeEmbedder) Model() string { return f.model }

func (f *fakeEmbedder) Embed(_ context.Context, texts []string, _ embed.InputKind) ([][]float32, embed.Usage, error) {
	f.calls++
	if f.calls == f.failAt {
		return nil, embed.Usage{}, fmt.Errorf("%w: status 503", embed.ErrUnavailable)
	}
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, ok := f.vectors[t]
		if !ok {
			return nil, embed.Usage{}, fmt.Errorf("no vector for %q", t)
		}
		out[i] = v
	}
	return out, embed.Usage{}, nil
}

// seeded makes the vectors of a test the same on every run.
func seeded(seed int64) *rand.Rand {
	return rand.New(rand.NewSource(seed)) //nolint:gosec // test data, not a secret
}

func randomVector(r *rand.Rand) []float32 {
	v := make([]float32, 1024)
	for i := range v {
		v[i] = float32(r.NormFloat64())
	}
	return v
}

// near moves v by noise of size eps in every dimension.
func near(r *rand.Rand, v []float32, eps float64) []float32 {
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x + float32(eps*r.NormFloat64())
	}
	return out
}

// seedText is one indexed text and the documents of kind that use it.
type seedText struct {
	body string
	kind string
	docs []string
	vec  []float32
}

// seedTexts writes the texts and links straight to the tables and returns an
// embedder that knows every vector, query included under its own body.
func seedTexts(t *testing.T, pool *pgxpool.Pool, texts []seedText) *fakeEmbedder {
	t.Helper()
	emb := &fakeEmbedder{model: embed.Model, vectors: map[string][]float32{}}
	for _, st := range texts {
		id := TextID(st.body)
		if _, err := pool.Exec(t.Context(), `INSERT INTO indexed_text (text_id, body) VALUES ($1, $2)`, id, st.body); err != nil {
			t.Fatalf("insert text %q: %v", st.body, err)
		}
		for _, doc := range st.docs {
			if _, err := pool.Exec(t.Context(), `INSERT INTO document_text (doc_kind, doc_id, text_id) VALUES ($1, $2, $3)`, st.kind, doc, id); err != nil {
				t.Fatalf("link %s: %v", doc, err)
			}
		}
		emb.vectors[st.body] = st.vec
	}
	return emb
}

func embedAll(t *testing.T, pool *pgxpool.Pool, emb embed.Embedder) {
	t.Helper()
	if _, err := NewIndexer(pool).EmbedMissing(t.Context(), emb, 256, ""); err != nil {
		t.Fatalf("EmbedMissing: %v", err)
	}
}

func TestMigrationAddsVectorColumns(t *testing.T) {
	pool := freshDatabase(t)
	var bin, half, model, index string
	err := pool.QueryRow(t.Context(), `
SELECT format_type(b.atttypid, b.atttypmod), format_type(h.atttypid, h.atttypmod), format_type(m.atttypid, m.atttypmod),
       pg_get_indexdef('indexed_text_emb_bin_idx'::regclass)
FROM pg_attribute b, pg_attribute h, pg_attribute m
WHERE b.attrelid = 'indexed_text'::regclass AND b.attname = 'emb_bin'
  AND h.attrelid = b.attrelid AND h.attname = 'emb_half'
  AND m.attrelid = b.attrelid AND m.attname = 'model'`).Scan(&bin, &half, &model, &index)
	if err != nil {
		t.Fatalf("read columns: %v", err)
	}
	if bin != "bit(1024)" || half != "halfvec(256)" || model != "text" {
		t.Errorf("columns = %s, %s, %s; want bit(1024), halfvec(256), text", bin, half, model)
	}
	if want := "USING hnsw (emb_bin bit_hamming_ops)"; !strings.Contains(index, want) {
		t.Errorf("index = %s, want %s", index, want)
	}
}

func TestEmbedMissingStoresBothRepresentationsAndResumes(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(1)
	var texts []seedText
	for i := range 5 {
		texts = append(texts, seedText{body: fmt.Sprintf("texto %d", i), kind: "contract", docs: []string{fmt.Sprintf("C%d", i)}, vec: randomVector(r)})
	}
	emb := seedTexts(t, pool, texts)
	dump := filepath.Join(t.TempDir(), "full.f16")
	ix := NewIndexer(pool)

	// A write cut short by an earlier run left half a record behind.
	if err := os.WriteFile(dump, append([]byte(dumpHeader), make([]byte, 100)...), 0o600); err != nil {
		t.Fatal(err)
	}
	emb.failAt = 2
	n, err := ix.EmbedMissing(t.Context(), emb, 2, dump)
	if !errors.Is(err, embed.ErrUnavailable) || n != 2 {
		t.Fatalf("interrupted run = %d, %v; want 2 texts and the provider error", n, err)
	}
	if n, err := ix.EmbedMissing(t.Context(), emb, 2, dump); err != nil || n != 3 {
		t.Fatalf("resumed run = %d, %v; want the 3 texts still missing", n, err)
	}
	if n, err := ix.EmbedMissing(t.Context(), emb, 2, dump); err != nil || n != 0 {
		t.Fatalf("third run = %d, %v; want nothing left", n, err)
	}

	assertStored(t, pool, texts)
	assertDump(t, dump, texts)
}

// assertStored checks each text holds the signs and the leading 256
// dimensions of its vector, and the model.
func assertStored(t *testing.T, pool *pgxpool.Pool, texts []seedText) {
	t.Helper()
	for _, st := range texts {
		bits := pgtype.Bits{Bytes: embed.Binarize(st.vec), Len: 1024, Valid: true}
		var sameBin bool
		var halfDistance float64
		var model string
		err := pool.QueryRow(t.Context(), `SELECT emb_bin = $2::bit(1024), emb_half <=> $3::text::halfvec, model FROM indexed_text WHERE text_id = $1`,
			TextID(st.body), bits, halfvecLiteral(embed.Truncate(st.vec, 256))).Scan(&sameBin, &halfDistance, &model)
		if err != nil {
			t.Fatalf("read vectors of %q: %v", st.body, err)
		}
		if !sameBin || halfDistance > 1e-5 || model != embed.Model {
			t.Errorf("%q: emb_bin equal %v, emb_half distance %g, model %q", st.body, sameBin, halfDistance, model)
		}
	}
}

// assertDump checks the dump holds one record per text, each its id followed
// by its full vector in half precision.
func assertDump(t *testing.T, path string, texts []seedText) {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // a file of the test's own temporary directory
	if err != nil {
		t.Fatal(err)
	}
	const record = 32 + 2*1024
	if string(raw[:8]) != dumpHeader || len(raw) != 8+len(texts)*record {
		t.Fatalf("dump has %d bytes, want the header and %d records of %d", len(raw), len(texts), record)
	}
	raw = raw[8:]
	byID := map[string][]float32{}
	for _, st := range texts {
		byID[hex.EncodeToString(TextID(st.body))] = st.vec
	}
	for off := 0; off < len(raw); off += record {
		v, ok := byID[hex.EncodeToString(raw[off:off+32])]
		if !ok {
			t.Fatalf("record at %d has an unknown text id", off)
		}
		if got := binary.LittleEndian.Uint16(raw[off+32:]); got != binary.LittleEndian.Uint16(embed.HalfBytes(v[:1])) {
			t.Errorf("record at %d: first component %#04x does not match its vector", off, got)
		}
	}
}

func TestEmbedMissingRefusesAFileThatIsNotADump(t *testing.T) {
	pool := freshDatabase(t)
	emb := seedTexts(t, pool, []seedText{{body: "a", kind: "contract", docs: []string{"C1"}, vec: randomVector(seeded(8))}})
	other := filepath.Join(t.TempDir(), "notas.txt")
	if err := os.WriteFile(other, []byte("not a dump, keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewIndexer(pool).EmbedMissing(t.Context(), emb, 2, other); err == nil {
		t.Fatal("EmbedMissing wrote into a file that is not a dump")
	}
	if got, _ := os.ReadFile(other); string(got) != "not a dump, keep me" { //nolint:gosec // a file of the test's own temporary directory
		t.Fatalf("the file changed to %q", got)
	}
}

func denseService(pool *pgxpool.Pool, emb embed.Embedder) *Service {
	return NewService(pool, emb, platform.NewClock(&now))
}

// searchContracts runs r over contracts and returns the hits' ids in order.
func searchContracts(t *testing.T, s *Service, r Request) (Response, []string) {
	t.Helper()
	r.Corpus = CorpusContracts
	resp, err := s.Search(t.Context(), r)
	if err != nil {
		t.Fatalf("Search(%+v): %v", r, err)
	}
	ids := make([]string, len(resp.Hits))
	for i, h := range resp.Hits {
		ids[i] = h.DocID
	}
	return resp, ids
}

func TestDenseRanksContractsByVector(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(2)
	target := randomVector(r)
	emb := seedTexts(t, pool, []seedText{
		{body: "mantenimiento de vias", kind: "contract", docs: []string{"C1", "C2"}, vec: near(r, target, 0.05)},
		{body: "reparacion de carreteras", kind: "contract", docs: []string{"C3"}, vec: near(r, target, 0.6)},
		{body: "suministro de papeleria", kind: "contract", docs: []string{"C4"}, vec: randomVector(r)},
		// Closest of all, but only a tender uses it.
		{body: "obras viales", kind: "tender", docs: []string{"T1"}, vec: target},
	})
	embedAll(t, pool, emb)
	emb.vectors["vias"] = target

	for _, v := range []Variant{VariantDense, VariantDenseBinOnly, VariantDenseHalfHNSW} {
		resp, got := searchContracts(t, denseService(pool, emb), Request{Query: "vias", Variant: v})
		if !slices.Equal(got, []string{"C1", "C2", "C3", "C4"}) {
			t.Errorf("%s: hits = %v, want C1 and C2 (same text), then C3, then C4; never the tender", v, got)
			continue
		}
		h := resp.Hits[0]
		if h.DocKind != "contract" || h.TextID != hex.EncodeToString(TextID("mantenimiento de vias")) || h.Ranks[string(v)] != 1 || resp.Hits[1].Ranks[string(v)] != 1 {
			t.Errorf("%s: first hit = %+v; want the contract, its text id and rank 1 shared with C2", v, h)
		}
		if h.Score <= resp.Hits[2].Score || math.IsNaN(h.Score) {
			t.Errorf("%s: scores = %g, %g; want the nearer text first", v, h.Score, resp.Hits[2].Score)
		}
	}
}

// A zero vector has no cosine: it is left out instead of breaking the
// response with a NaN score.
func TestDenseSkipsZeroVectors(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(7)
	emb := seedTexts(t, pool, []seedText{
		{body: "a", kind: "contract", docs: []string{"C1"}, vec: randomVector(r)},
		{body: "b", kind: "contract", docs: []string{"C2"}, vec: make([]float32, 1024)},
	})
	embedAll(t, pool, emb)
	emb.vectors["q"] = randomVector(r)
	for _, v := range []Variant{VariantDense, VariantDenseHalfHNSW} {
		if _, got := searchContracts(t, denseService(pool, emb), Request{Query: "q", Variant: v}); !slices.Equal(got, []string{"C1"}) {
			t.Errorf("%s: hits = %v, want C1 only", v, got)
		}
	}
}

func TestDenseQueryIsNormalized(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(3)
	emb := seedTexts(t, pool, []seedText{{body: "a", kind: "contract", docs: []string{"C1"}, vec: randomVector(r)}})
	embedAll(t, pool, emb)
	emb.vectors["obras viales"] = randomVector(r)
	if _, got := searchContracts(t, denseService(pool, emb), Request{Query: "  OBRAS\tviales ", Variant: VariantDense}); !slices.Equal(got, []string{"C1"}) {
		t.Fatalf("hits = %v, want C1", got)
	}
}

// More than 400 tender texts sit closer to the query than any contract text:
// the index scan goes on past them instead of returning nothing.
func TestDenseKeepsScanningPastTenderTexts(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(4)
	target := randomVector(r)
	var texts []seedText
	for i := range 600 {
		texts = append(texts, seedText{body: fmt.Sprintf("proceso %d", i), kind: "tender", docs: []string{fmt.Sprintf("T%d", i)}, vec: near(r, target, 0.1)})
	}
	for i := range 2000 {
		texts = append(texts, seedText{body: fmt.Sprintf("contrato %d", i), kind: "contract", docs: []string{fmt.Sprintf("C%04d", i)}, vec: near(r, target, 1.5)})
	}
	emb := seedTexts(t, pool, texts)
	embedAll(t, pool, emb)
	emb.vectors["q"] = target
	// With statistics, and without the sequential scan, the planner reads the
	// HNSW index in distance order and filters it, as on the lab corpus where
	// almost every text is a contract's.
	if _, err := pool.Exec(t.Context(), `ANALYZE; DO $$BEGIN EXECUTE format('ALTER DATABASE %I SET enable_seqscan = off', current_database()); END$$`); err != nil {
		t.Fatal(err)
	}
	pool.Reset()
	assertUsesHNSW(t, pool, target)
	if _, got := searchContracts(t, denseService(pool, emb), Request{Query: "q", Variant: VariantDense, Limit: 100}); len(got) != 100 {
		t.Fatalf("hits = %d, want 100 contracts", len(got))
	}
}

// assertUsesHNSW checks the first stage of dense reads the HNSW index, the
// path where the filter on contracts can drop candidates.
func assertUsesHNSW(t *testing.T, pool *pgxpool.Pool, query []float32) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), denseSettings); err != nil {
		t.Fatal(err)
	}
	sql, args := denseStatement(VariantDense, query, embed.Model)
	rows, err := tx.Query(t.Context(), "EXPLAIN "+sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan, "\n"), "indexed_text_emb_bin_idx") {
		t.Fatalf("the plan does not read the HNSW index:\n%s", strings.Join(plan, "\n"))
	}
}

func TestDenseRefusesMixedModels(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(5)
	emb := seedTexts(t, pool, []seedText{
		{body: "a", kind: "contract", docs: []string{"C1"}, vec: randomVector(r)},
		{body: "b", kind: "contract", docs: []string{"C2"}, vec: randomVector(r)},
	})
	embedAll(t, pool, emb)
	if _, err := pool.Exec(t.Context(), `UPDATE indexed_text SET model = 'otro/modelo' WHERE body = 'b'`); err != nil {
		t.Fatal(err)
	}
	emb.vectors["q"] = randomVector(r)
	for _, v := range []Variant{VariantDense, VariantDenseBinOnly, VariantDenseHalfHNSW} {
		_, err := denseService(pool, emb).Search(t.Context(), Request{Corpus: CorpusContracts, Query: "q", Variant: v})
		if !errors.Is(err, ErrModelMismatch) {
			t.Errorf("%s: err = %v, want ErrModelMismatch", v, err)
		}
	}
}

func TestDensePagesOverContracts(t *testing.T) {
	pool := freshDatabase(t)
	r := seeded(6)
	var docs []string
	for i := range 5 {
		docs = append(docs, fmt.Sprintf("C%d", i))
	}
	emb := seedTexts(t, pool, []seedText{{body: "a", kind: "contract", docs: docs, vec: randomVector(r)}})
	embedAll(t, pool, emb)
	emb.vectors["q"] = randomVector(r)
	s := denseService(pool, emb)
	first, a := searchContracts(t, s, Request{Query: "q", Variant: VariantDense, Limit: 3})
	second, b := searchContracts(t, s, Request{Query: "q", Variant: VariantDense, Limit: 3, Cursor: first.NextCursor})
	if got := append(a, b...); !slices.Equal(got, docs) || second.NextCursor != "" {
		t.Fatalf("pages = %v then %v (next %q), want %v and no third page", a, b, second.NextCursor, docs)
	}
}

func TestFTSOverContracts(t *testing.T) {
	pool := freshDatabase(t)
	seedTexts(t, pool, []seedText{
		{body: "mantenimiento de vías terciarias", kind: "contract", docs: []string{"C1", "C2"}},
		{body: "mantenimiento de vías urbanas y vías rurales", kind: "contract", docs: []string{"C3"}},
		{body: "mantenimiento de vías del proceso", kind: "tender", docs: []string{"T1"}},
		{body: "suministro de papelería", kind: "contract", docs: []string{"C4"}},
	})
	s := NewService(pool, nil, platform.NewClock(&now))
	resp, a := searchContracts(t, s, Request{Query: "vias", Limit: 2})
	next, b := searchContracts(t, s, Request{Query: "vias", Limit: 2, Cursor: resp.NextCursor})
	if got := append(a, b...); !slices.Equal(got, []string{"C3", "C1", "C2"}) || next.NextCursor != "" {
		t.Fatalf("hits = %v, want C3 (two matches), then C1 and C2; no tender, no third page", append(a, b...))
	}
	if resp.Hits[0].Ranks["fts"] != 1 || resp.Hits[1].Ranks["fts"] != 2 || next.Hits[0].Ranks["fts"] != 2 {
		t.Errorf("ranks = %v, %v, %v; want 1, 2, 2", resp.Hits[0].Ranks, resp.Hits[1].Ranks, next.Hits[0].Ranks)
	}
}
