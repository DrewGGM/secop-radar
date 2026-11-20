# secop-radar

Search engine and investigator agent over Colombia's public procurement open data (SECOP II on datos.gov.co), with every quality claim measured against a baseline.

**Status: design phase.** The specification, architecture, security and quality baselines, evaluation plan and task plan are written; no application code exists yet. Implementation starts with milestone M0 (walking skeleton) on 2026-11-23.

## The problem

Colombian public procurement is published as open data, but finding anything in it is still manual work.

- **A small supplier** has to scan about 20,000 new tender rows per week, of which only about 4,000 are open for bids at any given time. The available filter is a category code plus a keyword; the code is often missing and the tender wording rarely matches how the company describes itself.
- **A journalist or compliance analyst** asks questions that cross tables: which suppliers share a legal representative, which public bodies repeatedly award competitive tenders to a single bidder, which contracts look alike across agencies. Answering them today means downloading millions of rows and writing queries by hand.

## What it does

- **Match:** a company describes what it does; the system returns the open tenders that fit, ranked, with the reason for each match, plus a subscribable feed of new matches.
- **Investigate:** supplier networks (shared legal representatives, co-bidders), single-bidder awards and buyer concentration, similar contracts across agencies, natural-language questions over the tables with the executed SQL shown, and a multi-step investigator agent whose every claim cites official records.
- **Integrate:** a read-only Model Context Protocol server exposing the same tools.
- **Measure:** an evaluation harness with four labeled sets, baselines, ablations, and cost and latency per query. Every published number can be regenerated from this repository.

Natural persons are never searchable or shown by name; identifiers are pseudonymized before the first write. Signals are presented as observed facts with their evidence, not as accusations.

## Architecture

- **Modular monolith in Go**: one binary with subcommands (`serve`, `ingest`, `embed`, `graph`, `mcp`, …), React + TypeScript UI embedded in it.
- **PostgreSQL + pgvector** as the only store: tables, Spanish full-text search, vectors, entity graph, traces and the spend ledger.
- **Embeddings at million-record scale**: Qwen3-Embedding-0.6B; 1,024-bit binary vectors for the first stage (HNSW, Hamming) and 256-dim half-precision vectors for rescoring, 640 bytes per text instead of 4,096.
- **Hybrid retrieval**: native full-text + dense, reciprocal rank fusion, cross-encoder reranking; BM25 measured as an ablation row.
- **GraphRAG-style entity graph** built from structured keys (supplier, legal representative, tender), not LLM extraction.
- **Verifiable text-to-SQL** over read-only views, guarded by the PostgreSQL parser, a read-only role and a cost limit.
- **Investigator agent**: a single bounded tool loop (8 steps, per-investigation and daily spend caps) with citation validation in code.
- **Evaluation in Python**, black-box through the HTTP API, against published frozen snapshots.
- Two deployments of the same code: a **lab** with the full corpus (5.7 M contracts) where measurements happen, and a **public demo** with a slice that fits free tiers and a daily spend cap that disables paid features instead of billing.

## Planned results

The table below is rebuilt with `uv run --project eval python -m radar_eval.report --readme README.md`. Targets come from the product spec.

<!-- results:start -->
| Metric | Baseline | Target | Result |
|---|---|---|---|
| Matching nDCG@10, company profile → open tenders (test split) | Category code + keyword filter | Baseline + 10 points | pending |
| Recall@10 of binary + rescoring vs exact search, ≤ 640 bytes/text | Exact search = 1.00 | ≥ 0.95 | pending |
| Text-to-SQL execution accuracy (test split) | Zero-shot, single attempt | ≥ 80 % | pending |
| Investigator agent success rate, all claims cited (test split) | Single-step answer with search | ≥ 70 % | pending |
| Median cost per query (search / investigation) | — | ≤ 0.0001 / ≤ 0.02 USD | pending |
| p95 latency, warm (search / investigation) | — | ≤ 1.5 s / ≤ 30 s | pending |
<!-- results:end -->

## Repository layout (planned)

```
cmd/radar/            single binary and its subcommands
internal/             Go packages: platform, socrata, ingest, catalog, embed, search,
                      match, graph, llm, budget, sqlqa, toolset, agent, mcpserver,
                      httpapi, snapshot
migrations/           forward-only SQL migrations
api/openapi.yaml      REST contract
web/                  React + TypeScript UI (embedded in the binary)
eval/                 Python evaluation harness, labeled datasets, results
deploy/               Dockerfile and compose file (lab and CI)
testdata/             recorded API pages and a small transformed sample
scripts/              smoke test, probes and CI checks
docs/                 design documents (Spanish)
```

## Documentation

The design is in Spanish under [`docs/`](docs/blueprint.md): product spec, data sources, architecture and ADRs, security baseline, quality baseline, testing strategy, evaluation plan and the task plan.

## Quick start (once M0 is built)

```bash
docker compose -f deploy/compose.yaml up -d --wait --build
scripts/smoke.sh http://localhost:8080
```

This runs the full system on a bundled data sample with no third-party credentials; features that need model providers show as unavailable.

## License

Code: [MIT](LICENSE). Data from datos.gov.co, including the sample and labeled datasets in this repository: CC BY-SA 4.0, "Fuente: Portal de Datos Abiertos www.datos.gov.co".
