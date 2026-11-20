# Línea base de calidad, confiabilidad y operación

Todos los comandos se ejecutan desde la raíz del repositorio en bash (Git Bash en Windows). Cada regla de este documento es un comando que falla con código distinto de cero o no es una regla.

## 1. Reglas de código

### Comunes
- **Nombres:** los de la columna "Nombre en el código" del [glosario](prd.md#glosario) (AD-7). `Tender`, nunca `Process` ni `Licitacion`. Variables y funciones en inglés; textos de interfaz y mensajes de error en español.
- **Tamaño:** funciones ≤ 50 líneas (se parte a partir de 60), archivos ≤ 400 líneas, complejidad ciclomática ≤ 10, anidamiento ≤ 3. Guardas al inicio; el camino feliz sin sangría extra.
- **Comentarios:** explican por qué, no qué. Nada de código comentado.
- **Configuración:** solo `platform.Load` lee variables de entorno, y valida todo al arrancar; un valor inválido detiene el proceso con un mensaje que nombra la variable.
- **Tiempo:** el código de dominio usa `platform.Clock`; `time.Now` directo solo en `internal/platform` y en pruebas (ADR-0007).
- **Sin paquetes cajón:** prohibidos `utils`, `common`, `helpers`, `shared` (architecture.md §5).
- **Dependencias nuevas:** una línea en el ADR que las motive (nombre, licencia, costo de salida). Sin ADR, no entran.
- **Regla de tres:** se duplica dos veces antes de extraer.

### Go
- `gofmt`, `go vet` y `golangci-lint` con `.golangci.yml`: `errcheck`, `govet`, `staticcheck`, `unused`, `ineffassign`, `gosec`, `bodyclose`, `noctx`, `sqlclosecheck`, `rowserrcheck`, `errorlint`, `contextcheck`, `cyclop` (máx. 10), `funlen` (60 líneas, 40 sentencias), `nestif` (3), `gocognit` (15) y `forbidigo` con estas prohibiciones fuera de `internal/platform`: `time.Now`, `os.Getenv`, `http.DefaultClient`, `fmt.Print*`, `log.Print*`.
- **Errores:** nunca se ignoran. Se envuelven con `fmt.Errorf("<operación> <id>: %w", err)`. Los errores de dominio son centinelas por paquete (`catalog.ErrNotFound`, `search.ErrInvalidVariant`, `budget.ErrExhausted`, `sqlqa.ErrRejected`, `llm.ErrUnavailable`) y se comparan con `errors.Is`/`errors.As`. Solo `httpapi` y `mcpserver` traducen errores a códigos del sobre (architecture.md §7). Se registra una vez, en el borde, con `request_id`; quien devuelve el error no lo registra.
- **Contexto:** todo método que hace E/S recibe `ctx context.Context` como primer argumento y respeta su cancelación.
- **E/S en los bordes:** las funciones puras de architecture.md §5 no reciben `*pgxpool.Pool` ni `*http.Client`.
- **SQL:** constantes en el paquete dueño de la tabla; parámetros enlazados siempre; toda consulta de lectura lleva `LIMIT`.

### TypeScript (web)
- `tsconfig` con `strict: true`; ESLint con `typescript-eslint` estricto, `react/no-danger: error`, `@typescript-eslint/no-explicit-any: error`, `complexity: [error, 10]`, `max-lines-per-function: [warn, 50]`.
- Textos visibles en `web/src/i18n/es.ts` (un solo idioma en v1, pero sin cadenas sueltas en componentes); montos con `Intl.NumberFormat('es-CO', { style: 'currency', currency: 'COP' })`; fechas guardadas en UTC y mostradas en `America/Bogota`.
- Accesibilidad: WCAG 2.2 AA; HTML semántico; `@axe-core/playwright` en las pruebas de extremo a extremo sin violaciones serias ni críticas.

### Python (eval)
- `ruff check` (reglas `E`, `F`, `I`, `B`, `UP`, `SIM`, `C90` con complejidad 10), `ruff format`, `mypy --strict` sobre `eval/radar_eval`.
- Las métricas son funciones puras con pruebas contra valores calculados a mano.

### Lista de revisión de cada cambio
Corrección (casos de borde del PRD, errores manejados) · Diseño (sin capas de paso, respeta las reglas de importación) · Nombres del glosario · Pruebas que afirman comportamiento · Rendimiento (sin N+1, `LIMIT` en toda lectura) · Seguridad (validación en el borde, sin secretos, sin datos personales en registros) · Nada fuera de "Tocar solo" de la tarea.

## 2. Funciones de aptitud

Una por característica de [architecture.md §2](architecture.md) como mínimo.

| Característica | Función de aptitud | Comando | Disparo | Umbral | Tipo |
|---|---|---|---|---|---|
| **Evaluabilidad (rectora)** | Todas las variantes producen resultados y nDCG@10 de desarrollo no cae más de 2 puntos | `uv run --project eval python -m radar_eval.ci_gate --reference eval/results/reference-dev.json --max-drop 0.02` | Cada push a `main` (variantes sin proveedor); L4 local (todas) | 0 variantes vacías; caída ≤ 0,02 | Holística, dinámica |
| Evaluabilidad | Toda `search.Variant` declarada tiene fila en la tabla de ablación | `go test ./internal/search/ -run TestEveryVariantHasAblationRow` | Cada PR | 0 faltantes | Atómica, estática |
| Evaluabilidad | Reproducibilidad de una cifra publicada | `uv run --project eval python -m radar_eval.reproduce --row match/hybrid_rerank --tolerance 0.005` | Al cerrar cada ciclo | Diferencia ≤ 0,005 | Holística, manual |
| Costo | El tope cierra por defecto y nunca se supera con reservas concurrentes | `go test -tags integration ./internal/budget/...` | Cada PR | 0 fallos | Atómica |
| Costo | Costo mediano por consulta dentro de SM-5 | `uv run --project eval python -m radar_eval.report --check-cost` | Cada ejecución de evaluación | Búsqueda ≤ 0,0001 USD; investigación ≤ 0,02 USD | Holística, estática |
| Costo | Tamaño de la base pública | `scripts/check-db-size.sh "$RADAR_DEMO_DATABASE_URL" 900` | Semanal (flujo programado) | ≤ 900 MB | Atómica, continua |
| Privacidad | `$select` ⊆ lista permitida; centinela ausente | `go test ./internal/ingest/ -run 'TestAllowlist|TestSentinel|TestClassify'` | Cada PR | 0 fallos | Atómica |
| Privacidad | Ninguna columna prohibida en el esquema; ningún proveedor natural con nombre; vistas `qa` sin columnas personales | `go test -tags integration ./internal/catalog/ ./internal/sqlqa/ -run 'TestPrivacyInvariants|TestQaViewsHaveNoPersonalColumns'` | Cada PR | 0 | Atómica |
| Rendimiento | p95 de búsqueda e investigación | `uv run --project eval python -m radar_eval.report --check-slo` | Cada ejecución de evaluación | Búsqueda ≤ 1,5 s; investigación ≤ 30 s | Holística, estática |
| Rendimiento | Tiempo dentro de la base en la rama semántica | `go test -tags integration ./internal/search/ -run TestDenseQueryPlanUsesIndex` | Cada PR | El plan usa el índice HNSW | Atómica |
| Instalabilidad | Un comando levanta el sistema con la muestra y sin credenciales | `docker compose -f deploy/compose.yaml up -d --wait --build && scripts/smoke.sh http://localhost:8080` | Cada PR | Prueba de humo en verde | Holística |
| Seguridad | Rol de solo lectura y guarda de consultas | `go test -tags integration ./internal/sqlqa/ -run 'TestReadOnlyRole|TestGuard'` | Cada PR | 0 fallos | Atómica |
| Seguridad | Casos de abuso de [security-baseline.md §4](security-baseline.md) | Pruebas nombradas en cada caso, dentro de L2 y L3 | Cada PR | 0 fallos | Atómica |
| Seguridad | Vulnerabilidades conocidas | `go tool govulncheck ./... && osv-scanner scan source --recursive .` | Cada PR y semanal | 0 altas o críticas | Atómica, continua |
| Seguridad | Secretos y fijación de versiones | `gitleaks detect --no-banner --redact && scripts/check-pinned-actions.sh .github/workflows && scripts/check-pinned-images.sh deploy/compose.yaml deploy/Dockerfile` | Cada PR | 0 | Atómica |
| Modularidad | Reglas de importación, paquetes cajón y `time.Now` | `go test ./internal/archtest/...` | Cada PR | 0 violaciones | Atómica, estática |
| Vigencia (temporal) | Dependencias con más de 12 meses sin actualizar | Dependabot semanal; revisión mensual de capas gratuitas (R-5) | Semanal y mensual | 0 sin revisar | Manual |

## 3. Puertas de CI

Archivo `.github/workflows/ci.yml`, acciones fijadas por SHA, `permissions: contents: read`. Un trabajo falla, la fusión se bloquea.

| Trabajo | Cuándo | Comandos |
|---|---|---|
| `lint` | Todo push y PR | `test -z "$(gofmt -l .)"` · `go vet ./...` · `golangci-lint run` · `pnpm --dir web install --frozen-lockfile` · `pnpm --dir web lint` · `pnpm --dir web typecheck` · `uv sync --project eval --frozen` · `uv run --project eval ruff check eval` · `uv run --project eval ruff format --check eval` · `uv run --project eval mypy eval/radar_eval` |
| `unit` | Todo push y PR | `go test -race -count=1 ./...` · `go test -coverprofile=cover.out ./internal/... && go tool go-test-coverage --config=.testcoverage.yml` · `go test ./internal/archtest/...` · `pnpm --dir web test --run` · `uv run --project eval pytest eval/tests -q` |
| `integration` | Todo push y PR | `docker compose -f deploy/compose.yaml up -d --wait db` · `go test -tags integration -count=1 ./...` |
| `contract` | Todo push y PR | `pnpm --dir web exec redocly lint ../api/openapi.yaml` · `go test ./internal/httpapi/ -run TestOpenAPIConformance` |
| `smoke` | Todo push y PR | `docker compose -f deploy/compose.yaml up -d --wait --build` · `scripts/smoke.sh http://localhost:8080` |
| `security` | Todo push, PR y semanal | `go tool govulncheck ./...` · `osv-scanner scan source --recursive .` · `gitleaks detect --no-banner --redact` · `scripts/check-pinned-actions.sh .github/workflows` · `scripts/check-pinned-images.sh deploy/compose.yaml deploy/Dockerfile` |
| `e2e` | Push a `main` | `docker compose -f deploy/compose.yaml up -d --wait --build` · `pnpm --dir web exec playwright test` |
| `eval-gate` | Push a `main` | `go run ./cmd/radar snapshot restore --id "$(jq -r '.snapshot' eval/datasets/match/dataset.json)"` · `RADAR_SNAPSHOT="$(jq -r '.snapshot_at' eval/datasets/match/dataset.json)" docker compose -f deploy/compose.yaml up -d --wait app` · `uv run --project eval python -m radar_eval.ci_gate --reference eval/results/reference-dev.json --max-drop 0.02 --variants baseline,fts` |

Despliegue (`.github/workflows/deploy.yml`): en push a `main` con CI en verde y aprobación del entorno `demo`: construir la imagen, etiquetarla con el SHA del commit, `radar migrate` contra la base pública, desplegar, `scripts/smoke.sh "$RADAR_DEMO_URL"`. Si la prueba de humo falla, se vuelve a desplegar la imagen del commit anterior.

## 4. Objetivos de nivel de servicio (instancia pública)

El arranque en frío está aceptado (architecture.md §2, (M, B)); la primera petición tras la suspensión se excluye de los SLI de latencia y se reporta aparte.

| SLO | SLI | Objetivo | Ventana | Fuente |
|---|---|---|---|---|
| SLO-1 Disponibilidad | Respuestas no 5xx sobre total en `/v1/*`, sin contar 429 | 99 % | 30 días | Métrica de peticiones por código de la plataforma y `http_requests_total` |
| SLO-2 Latencia de búsqueda | p95 de `GET /v1/tenders` y `GET /v1/contracts` medido desde el cliente con el servicio activo | ≤ 1,5 s | Por ejecución de evaluación y sonda | `radar_eval.latency`, `scripts/probe.sh` |
| SLO-3 Frescura | Días en que la actualización diaria termina con éxito y `updated_at` tiene menos de 36 h | 95 % | 30 días | `GET /v1/meta` en la sonda |
| SLO-4 Latencia de investigación | p95 de investigaciones completas | ≤ 30 s | Por ejecución de evaluación | `radar_eval.latency` |

**Sonda:** `.github/workflows/probe.yml` cada 6 horas ejecuta `scripts/probe.sh "$RADAR_DEMO_URL"`: una búsqueda, `GET /v1/meta` y comprobación de frescura. Un fallo marca el flujo en rojo y la notificación de GitHub es la alerta. Cada 6 horas, y no cada hora, para no consumir las 100 CU-hora mensuales de Neon despertando la base (ADR-0002).

**Política de presupuesto de error (SLO-1: 1 % de 30 días):**
- Más del 50 % disponible: trabajo normal del plan.
- Menos del 25 %: la siguiente sesión de trabajo es de confiabilidad; no se despliegan cambios de recuperación.
- Agotado: congelación; solo se fusionan correcciones de confiabilidad hasta que la ventana vuelva a ser positiva.
- Excepción: solo el autor, por escrito en `docs/operacion/incidentes.md`, con fecha de vencimiento. Decide: el autor.

## 5. Observabilidad

- **Registros:** `log/slog` en JSON a la salida estándar. Campos fijos: `ts`, `level`, `msg`, `request_id`, `route`, `method`, `status`, `duration_ms`, `ip_hash` (8 hex, sal diaria). En búsquedas: `variant`, `degraded`, `candidates`. En llamadas con costo: `provider`, `model`, `tokens_in`, `tokens_out`, `cost_usd`. Nunca: el parámetro `token`, cabeceras `Authorization`, el texto de preguntas, documentos de identidad, nombres de representantes.
- **Métricas** (`/metrics`, formato Prometheus; las cuatro señales doradas primero):

| Métrica | Tipo | Etiquetas | Señal |
|---|---|---|---|
| `http_requests_total` | Contador | `route`, `code` | Tráfico, errores |
| `http_request_duration_seconds` | Histograma | `route` | Latencia |
| `db_pool_acquired_conns`, `db_pool_max_conns` | Medidor | — | Saturación |
| `provider_requests_total` | Contador | `provider`, `outcome` | Errores de integración |
| `provider_request_duration_seconds` | Histograma | `provider` | Latencia de integración |
| `circuit_breaker_open` | Medidor | `provider` | Estado del cortacircuitos |
| `budget_spent_usd` | Medidor | — | Costo |
| `search_degraded_total` | Contador | `reason` | Degradación |
| `ingest_rows_total` | Contador | `dataset`, `result` | Ingesta |
| `ingest_last_success_timestamp_seconds` | Medidor | `dataset` | Frescura |

- **Trazas de modelos:** tablas `investigation` y `sql_query_log` (pasos, argumentos, resumen de resultado, tokens, costo, duración). OpenTelemetry queda como punto de extensión (TD-3).
- **Alertas:** flujos de GitHub en rojo (CI, despliegue, ingesta programada, sonda, revisión semanal de tamaño y vulnerabilidades).

## 6. Estabilidad

Los tiempos máximos, reintentos y respaldos por integración son los de [architecture.md §10](architecture.md). Además:

| Patrón | Dónde | Regla |
|---|---|---|
| Estado estable | `radar purge` diario | Trazas y consultas a 90 días, claves de idempotencia a 24 h, perfiles sin acceso a 180 días, archivos crudos del laboratorio sin límite (son la fuente de reconstrucción) |
| Resultados acotados | Toda lectura | `LIMIT` explícito; 200 filas en consulta estructurada; 20 elementos y 4.000 caracteres por herramienta; 50 vecinos por salto |
| Gobernador | Ingesta | 4 peticiones simultáneas a la fuente |
| Mamparo | Investigaciones | Semáforo de 2 investigaciones simultáneas; no comparten el grupo de conexiones con la búsqueda más allá de 4 conexiones |
| Fallo rápido | Endpoints con costo | `budget.Gate.Reserve` antes de cualquier trabajo |
| Zona de sacrificio | Todo el servicio | Investigación → consulta estructurada → reordenamiento → rama semántica; la búsqueda léxica y las fichas se mantienen |

## 7. Entornos y despliegue

| Entorno | Qué es | Cómo se actualiza |
|---|---|---|
| Laboratorio | `deploy/compose.yaml` en la máquina del autor, corpus completo | `radar ingest`, `radar embed`, `radar graph` a mano o con el programador del sistema |
| CI | El mismo compose con la muestra `testdata/sample` | Cada push |
| Instancia pública | Contenedor en la plataforma elegida en T-008, base en Neon | Flujo `deploy.yml` (código) y `ingest-demo.yml` diario (datos) |

Estrategia: una sola instancia; despliegue por reemplazo de imagen que gestiona la plataforma; reversión = volver a desplegar la imagen del commit anterior. Migraciones solo hacia adelante y compatibles con la versión anterior del código, aplicadas antes de desplegar.

## 8. Guías de operación

| Síntoma | Diagnóstico | Mitigación |
|---|---|---|
| `ingest-demo` en rojo | `GET /v1/meta` muestra `status: failed` y el motivo (`schema_changed`, `volume_drop`, `source_unavailable`) | Esquema: revisar metadatos del conjunto y actualizar la lista permitida con un cambio a ADR-0004. Volumen: comparar con la fuente; si la fuente está bien, reintentar con `workflow_dispatch` |
| `BUDGET_EXHAUSTED` antes del mediodía | `budget_spent_usd` y registros con `cost_usd` por `ip_hash` | Si un origen concentra el gasto, bajar su cuota; si es tráfico legítimo, se acepta: el tope existe para esto |
| `UPSTREAM_UNAVAILABLE` sostenido | `circuit_breaker_open{provider}` = 1 | Comprobar la página de estado del proveedor; cambiar `RADAR_LLM_PROVIDER` a otro candidato medido |
| Base pública cerca de 900 MB | `scripts/check-db-size.sh` en rojo | `radar purge`; si persiste, acortar la ventana de 24 meses (`RADAR_DEMO_WINDOW_MONTHS`) |
| Solicitud de retiro | Correo al canal | [operacion/retiro-de-datos.md](operacion/retiro-de-datos.md) |
| Flujo programado deshabilitado | GitHub deshabilita los flujos programados de repositorios públicos sin actividad en 60 días **[S]** | Reactivar desde la pestaña de flujos; TD-8 |

Incidentes y su análisis sin culpables en `docs/operacion/incidentes.md`: cronología, causa raíz (cinco porqués), acciones con fecha.

## 9. Registro de deuda técnica

| ID | Deuda | Cuadrante | Interés | Plan de pago | Dueño | Revisión |
|---|---|---|---|---|---|---|
| TD-1 | Límite de tasa en memoria, válido solo con una instancia | Prudente, deliberada | Ninguno mientras haya una instancia | Mover a la base si se permiten más instancias | Autor | 2027-05-09 |
| TD-2 | Claves estáticas para MCP, sin OAuth | Prudente, deliberada | Emisión manual de claves | OAuth cuando exista un segundo cliente real (architecture.md §13) | Autor | 2027-05-09 |
| TD-3 | Sin trazas distribuidas OpenTelemetry | Prudente, deliberada | Depurar latencia por hop requiere leer registros | Añadir si p95 de investigación se acerca a 30 s | Autor | 2027-03-28 |
| TD-4 | Sin resolución difusa de proveedores | Prudente, deliberada | Nodos duplicados en la red | Medir en una muestra y reportar (PRD) | Autor | 2027-03-28 |
| TD-5 | BM25 solo en el laboratorio | Prudente, deliberada | La instancia pública no puede servir la variante BM25 | Ninguno salvo que BM25 gane la ablación por más de 3 puntos | Autor | 2027-02-14 |
| TD-6 | cgo por `pg_query_go` | Prudente, deliberada | Compilación cruzada más difícil; imagen con glibc | Ninguno mientras compile en CI | Autor | 2027-05-09 |
| TD-7 | Sin respaldo propio de perfiles y alertas en la instancia pública más allá de la restauración del proveedor | Prudente, deliberada | Pérdida de perfiles ante un borrado accidental | `pg_dump` semanal de `profile` y `alert` cifrado como artefacto del flujo si SM-7 supera 5 perfiles | Autor | 2027-04-15 |
| TD-8 | Actualización diaria de la demo en un flujo programado de GitHub | Prudente, deliberada | Se deshabilita tras 60 días sin actividad | Mover a un trabajo programado de la plataforma de contenedores si ocurre una vez | Autor | 2027-05-09 |

## 10. Herramientas de desarrollo y prueba

Fijadas en `go.mod` (directiva `tool`), `web/package.json` o en el flujo de CI por versión exacta en T-007 (A-12).

| Herramienta | Para qué | Dónde se fija |
|---|---|---|
| `golangci-lint` | Lint de Go | Acción de CI y binario local |
| `golang.org/x/vuln/cmd/govulncheck` | Vulnerabilidades alcanzables en Go | `go.mod` (`tool`) |
| `github.com/vladopajic/go-test-coverage` | Umbrales de cobertura por paquete | `go.mod` (`tool`) |
| `github.com/go-gremlins/gremlins` | Pruebas de mutación en núcleos de criticidad alta | `go.mod` (`tool`) |
| `github.com/getkin/kin-openapi` | Validar respuestas contra `api/openapi.yaml` en pruebas | `go.mod` |
| `osv-scanner`, `gitleaks`, `syft` | Vulnerabilidades en todos los lockfiles, secretos, SBOM | Acción de CI |
| Vitest, Playwright, `@axe-core/playwright`, `@redocly/cli` | Pruebas web, extremo a extremo, accesibilidad, lint de OpenAPI | `web/package.json` |
| pytest, hypothesis, ruff, mypy | Pruebas y calidad del arnés | `eval/pyproject.toml` |
