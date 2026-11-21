-- Forward-only: there is no Down section (architecture.md §6).

-- +goose Up
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS unaccent;

CREATE TABLE ingest_run (
    run_id         uuid PRIMARY KEY,
    dataset        text NOT NULL,
    started_at     timestamptz NOT NULL,
    finished_at    timestamptz,
    status         text NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    rows_seen      int NOT NULL DEFAULT 0,
    rows_changed   int NOT NULL DEFAULT 0,
    watermark      timestamptz,
    failure_reason text
);

-- row_hash lets ingestion skip the write when a source row did not change.
CREATE TABLE buyer (
    buyer_id   text PRIMARY KEY,
    nit        text,
    name       text,
    department text,
    city       text,
    level      text,
    row_hash   bytea NOT NULL
);

CREATE TABLE tender (
    tender_id         text PRIMARY KEY,
    portfolio_id      text,
    buyer_id          text REFERENCES buyer (buyer_id),
    title             text,
    description       text,
    method            text,
    base_price        numeric,
    published_at      timestamptz,
    bids_due_at       timestamptz,
    unspsc            text,
    unique_bidders    int,
    awarded           boolean,
    url               text,
    source_updated_at timestamptz,
    row_hash          bytea NOT NULL
);
