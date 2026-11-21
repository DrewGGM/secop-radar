-- Forward-only: there is no Down section (architecture.md §6).

-- +goose Up

-- unaccent() is only STABLE because it finds its dictionary through
-- search_path, and a generated column accepts only IMMUTABLE expressions. The
-- wrapper names the function and the dictionary by schema, and its SQL-standard
-- body is bound when it is created, so its result cannot change afterwards.
CREATE FUNCTION f_unaccent(text) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    RETURN public.unaccent('public.unaccent'::regdictionary, $1);

-- One row per distinct normalized text (architecture.md §6, texto único);
-- text_id is the SHA-256 of body.
CREATE TABLE indexed_text (
    text_id bytea PRIMARY KEY,
    body    text NOT NULL,
    tsv     tsvector GENERATED ALWAYS AS (to_tsvector('spanish', f_unaccent(body))) STORED
);

CREATE INDEX indexed_text_tsv_idx ON indexed_text USING gin (tsv);

-- Links every document to the text it is indexed under; many documents may
-- share one text.
CREATE TABLE document_text (
    doc_kind text NOT NULL CHECK (doc_kind IN ('tender', 'contract')),
    doc_id   text NOT NULL,
    text_id  bytea NOT NULL REFERENCES indexed_text (text_id),
    PRIMARY KEY (doc_kind, doc_id)
);

-- Expanding a matched text to its documents looks documents up by text.
CREATE INDEX document_text_text_id_idx ON document_text (text_id);
