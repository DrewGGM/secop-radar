-- Forward-only: there is no Down section (architecture.md §6).

-- +goose Up
-- supplier_id is the SECOP supplier code, which every dataset carries. The
-- checks repeat ADR-0004 in the schema, so no write path can store the name
-- of a natural person or a document that is neither a NIT of a legal person
-- nor a pseudonym.
CREATE TABLE supplier (
    supplier_id text PRIMARY KEY,
    kind        text NOT NULL CHECK (kind IN ('legal', 'natural')),
    doc_key     text NOT NULL,
    name        text,
    is_sme      boolean,
    department  text,
    CONSTRAINT supplier_natural_has_no_name CHECK (kind = 'legal' OR name IS NULL),
    CONSTRAINT supplier_doc_key_shape CHECK (
        (kind = 'legal' AND doc_key ~ '^[89][0-9]{8}$')
        OR (kind = 'natural' AND doc_key ~ '^[0-9a-f]{64}$'))
);

ALTER TABLE tender ADD COLUMN awarded_supplier_id text REFERENCES supplier (supplier_id);
