# Contributing

Work is planned task by task in [`docs/plan/tasks.md`](docs/plan/tasks.md). Read its "Cómo ejecutar este archivo" section first: one task per working session, implement exactly its "Hecho cuando" list, run its "Verificar" command, paste the output, commit, stop.

## Setup

Requirements: Go (version pinned in `go.mod`), Node with pnpm, Python with uv, Docker with Compose, `jq`, and bash (Git Bash on Windows). A C compiler is needed for `go test -race` and for the cgo-based SQL parser; CI always builds in Linux containers.

```bash
cp -n .env.example .env          # once; never commit .env
set -a; . ./.env; set +a         # in every new terminal
docker compose -f deploy/compose.yaml up -d --wait db
go run ./cmd/radar migrate
```

The compose database listens on port **54329** so it does not collide with a local PostgreSQL.

## Commands

| Purpose | Command |
|---|---|
| Run the service | `go run ./cmd/radar serve` |
| Whole system with sample data | `docker compose -f deploy/compose.yaml up -d --wait --build` |
| Smoke test | `scripts/smoke.sh http://localhost:8080` |
| L1 syntax and style | `test -z "$(gofmt -l .)" && go vet ./... && golangci-lint run && pnpm --dir web lint && pnpm --dir web typecheck && uv run --project eval ruff check eval && uv run --project eval ruff format --check eval && uv run --project eval mypy eval/radar_eval` |
| L2 unit tests | `go test -race -count=1 ./... && go test ./internal/archtest/... && pnpm --dir web test --run && uv run --project eval pytest eval/tests -q` |
| L3 integration | `docker compose -f deploy/compose.yaml up -d --wait --build && go test -tags integration -count=1 ./... && scripts/smoke.sh http://localhost:8080` |
| L4 milestone checks | see [`docs/testing-strategy.md` §4](docs/testing-strategy.md) |
| Coverage thresholds | `go test -coverprofile=cover.out ./internal/... && go tool go-test-coverage --config=.testcoverage.yml` |
| Evaluation on the dev split | `uv run --project eval python -m radar_eval.run --dataset match --split dev --variants all` |
| Regenerate the results table | `uv run --project eval python -m radar_eval.report --out eval/results/results.md --readme README.md` |

A command for a component that does not exist yet is skipped; the task that creates the component adds it to CI.

## Conventions

- **Names** follow the glossary in [`docs/prd.md`](docs/prd.md#glosario): `Tender`, `Contract`, `Buyer`, `Supplier`, `LegalRep`, `Profile`, `Match`, `Alert`, `Signal`, `Investigation`, `Variant`. Code and API in English; user-facing text and design docs in Spanish.
- **Module boundaries** are enforced by `internal/archtest`: only `ingest` imports `socrata`; only `embed` and `llm` call model providers; `sqlqa` sees views, never tables; no `utils`, `common`, `helpers` or `shared` packages.
- **Time** comes from `platform.Clock`, never `time.Now`, so evaluation can freeze "now" with `RADAR_SNAPSHOT`.
- **Configuration** is read only in `platform.Load` and validated at startup.
- **Errors** are wrapped with context and translated to the single error envelope only in `httpapi` and `mcpserver`.
- **Retrieval changes** ship as a named `Variant` with a row in `eval/ablations.yaml`.
- **Privacy**: no personal identifier in clear in any store, log, prompt or published file. Read [`docs/adr/ADR-0004-privacidad-por-construccion.md`](docs/adr/ADR-0004-privacidad-por-construccion.md) before touching ingestion.
- **Dependencies**: a new one needs a line (name, license, exit cost) in the ADR that motivates it.
- **Size**: functions ≤ 50 lines, files ≤ 400 lines, cyclomatic complexity ≤ 10.
- **Test split**: never tune on it; at most three runs per dataset, all logged.

## Branches and commits

- Branch: `t-0NN-<short-slug>`.
- Commit subject: `T-0NN: <verb> <object>` (for example `T-013: add sentinel test for pseudonymization`). Body: the Verify command and its output.
- One task, one commit. L-sized tasks may have one intermediate commit if L1 and L2 pass.

## Definition of Done

The full checklist is at the end of [`docs/plan/tasks.md`](docs/plan/tasks.md#definición-de-terminado). In short:

1. Every "Hecho cuando" item is implemented, with the tests the testing strategy requires for the component's criticality.
2. The task's Verify command was run fresh at the end and its output is in the commit or PR.
3. Nothing outside the task's "Tocar solo" list changed.
4. The diff was reviewed cold against the task block, including the security part of the review checklist.
5. CI is green; `api/openapi.yaml` and `.env.example` are updated if the task changed them; measurements are recorded with a date.

## Data and licensing

Code is MIT. Anything derived from datos.gov.co (sample data, labeled datasets, snapshots) is CC BY-SA 4.0 and must carry the attribution "Fuente: Portal de Datos Abiertos www.datos.gov.co". Never commit downloaded dumps, raw files, embeddings or `.env`.

## Reporting a data problem

Requests to correct or remove information follow [`docs/operacion/retiro-de-datos.md`](docs/operacion/retiro-de-datos.md).
