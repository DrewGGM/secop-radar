-- Forward-only: there is no Down section (architecture.md §6).

-- +goose Up

-- The two representations of ADR-0003, written by `radar embed`: the sign of
-- each of the 1,024 dimensions, and the leading 256 renormalized, in half
-- precision. model names the embedding model of both, so a search can refuse
-- to compare vectors of different models. The full vector is not stored.
ALTER TABLE indexed_text
    ADD COLUMN emb_bin  bit(1024),
    ADD COLUMN emb_half halfvec(256),
    ADD COLUMN model    text;

-- First stage of the dense search: candidates by Hamming distance. Rows
-- without a vector are not indexed. emb_half has no index (ADR-0003).
CREATE INDEX indexed_text_emb_bin_idx ON indexed_text USING hnsw (emb_bin bit_hamming_ops);
