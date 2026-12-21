-- Forward-only: there is no Down section (architecture.md §6).

-- +goose Up
-- A legal representative is kept only for a legal person (ADR-0004 §3): its
-- name in clear and, instead of its document, the "rep" pseudonym.
CREATE TABLE legal_rep (
    rep_id text PRIMARY KEY CHECK (rep_id ~ '^[0-9a-f]{64}$'),
    name   text
);

-- contracts is recounted from contract.rep_id, so loading a page twice does
-- not count its contracts twice; first_seen and last_seen are the earliest
-- and latest signing dates seen, or the source update of a contract without
-- one.
CREATE TABLE supplier_rep (
    supplier_id text NOT NULL REFERENCES supplier (supplier_id),
    rep_id      text NOT NULL REFERENCES legal_rep (rep_id),
    first_seen  date NOT NULL,
    last_seen   date NOT NULL,
    contracts   int NOT NULL DEFAULT 0,
    PRIMARY KEY (supplier_id, rep_id)
);
CREATE INDEX supplier_rep_rep_id ON supplier_rep (rep_id);

-- portfolio_id is the contract's proceso_de_compra, the key that joins it to
-- tender.portfolio_id (A-7). rep_id is the representative who signed for the
-- supplier, outside the diagram of architecture.md §6: without it
-- supplier_rep.contracts could not be counted idempotently. It has no foreign
-- key because contracts are written before their representatives.
CREATE TABLE contract (
    contract_id       text PRIMARY KEY,
    portfolio_id      text,
    buyer_id          text REFERENCES buyer (buyer_id),
    supplier_id       text REFERENCES supplier (supplier_id),
    rep_id            text CHECK (rep_id ~ '^[0-9a-f]{64}$'),
    object            text,
    method            text,
    value             numeric,
    signed_at         date,
    unspsc            text,
    url               text,
    source_updated_at timestamptz,
    row_hash          bytea NOT NULL
);
CREATE INDEX contract_portfolio_id ON contract (portfolio_id);
CREATE INDEX contract_supplier_id ON contract (supplier_id);

-- The join of contracts to tenders, and the orphan count of every contracts
-- page, look tenders up by portfolio.
CREATE INDEX tender_portfolio_id ON tender (portfolio_id);

ALTER TABLE ingest_run ADD COLUMN orphan_contracts int;
