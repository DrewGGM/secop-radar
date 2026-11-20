# Estrategia de pruebas

Tres ejes separados: qué tipos de prueba necesita cada componente (puertas TG0-TG6), cuánta cobertura según su criticidad, y cuánto cuesta cada prueba. La evaluación de calidad de recuperación y de respuestas no es una prueba unitaria: vive en [evaluation-plan.md](evaluation-plan.md) y corre por la API.

## 1. Tipos de prueba por componente

Criticidad: `BAJA`, `MEDIA`, `MEDIA-ALTA`, `ALTA`. TG0 (omitir) no aplica a ningún componente con código.

| Componente | Criticidad | TG1 Unitaria | TG2 Integración | TG3 Extremo a extremo | TG4 Contrato | TG5 Humo | TG6 Propiedades | TDD |
|---|---|---|---|---|---|---|---|---|
| `platform` (config, base, reloj) | MEDIA | Sí: validación de configuración | Sí: conexión y migraciones contra PostgreSQL real | — | — | — | — | No |
| `socrata` | MEDIA-ALTA | Sí: construcción de consultas SoQL | Sí: servidor `httptest` con 429, 5xx y páginas grabadas | — | — | — | — | No |
| `ingest` (lista permitida, privacidad, transformación) | **ALTA** | Sí | Sí: página grabada → base → archivo crudo, con centinela | — | — | — | Sí: `ClassifySupplier` (todo lo no conforme es natural), `Pseudonymize` (determinista, distinto por etiqueta), `ScrubText` (idempotente), `NormalizeText` (idempotente) | **Sí** |
| `ingest` (detector de esquema y volumen) | MEDIA-ALTA | Sí: tabla de casos de FR-5 | Sí | — | — | — | — | Sí |
| `catalog` | MEDIA-ALTA | — | Sí: `Upsert*` idempotente (dos ejecuciones, mismo conteo), invariantes de privacidad | — | — | — | — | No |
| `embed` | MEDIA | Sí: `Binarize`, `Truncate` | Sí: adaptadores contra `httptest` con respuestas grabadas | — | — | — | Sí: longitud de `Binarize` = 128 bytes; norma de `Truncate` = 1; truncar dos veces = truncar una | No |
| `search` | MEDIA-ALTA | Sí: `RRF`, selección de variante, degradación | Sí: cada variante contra la base con la muestra; plan de consulta usa HNSW | — | — | — | Sí: `RRF` (resultado sin duplicados, orden estable, un elemento en todas las listas no queda por debajo de uno que está en una sola con peor rango) | Sí en `RRF` |
| `match` | MEDIA-ALTA | Sí: `Reasons` (tabla por razón), validación de perfil | Sí: crear, coincidencias, borrar, token incorrecto | Sí: flujo US-2 en la interfaz | — | — | — | Sí en `Reasons` |
| `graph` | MEDIA-ALTA | Sí: redacción neutra de señales | Sí: construcción de aristas desde la muestra; vecindad acotada a 2 saltos y 50 por salto; señales con su evidencia | — | — | — | — | No |
| `budget` | **ALTA** | Sí | Sí: reservas concurrentes (50 gorrutinas) nunca superan el tope; fallo cerrado con la base caída | — | — | — | — | **Sí** |
| `llm` | MEDIA | Sí: cortacircuitos (cerrado → abierto → semiabierto) | Sí: adaptadores contra `httptest`; cliente falso con guion para el resto de pruebas | — | — | — | — | No |
| `sqlqa` (guarda) | **ALTA** | Sí: tabla de aceptación y rechazo (AB-7 a AB-9) | Sí: rol `radar_ro` contra PostgreSQL real; `EXPLAIN` con límite | — | — | — | Sí: toda consulta aceptada, envuelta, sigue siendo un único `SELECT` sobre `qa` | **Sí** |
| `sqlqa` (servicio) | MEDIA-ALTA | Sí: reintento único | Sí: con cliente de modelo falso | — | — | — | — | No |
| `toolset` | MEDIA-ALTA | Sí: validación de argumentos, recorte a 20 elementos y 4.000 caracteres, tokens de representante | Sí: cada herramienta contra la muestra | — | Sí: instantánea de nombres y esquemas de las seis herramientas | — | — | Sí |
| `agent` | MEDIA-ALTA | Sí: `ValidateCitations`, límites, `FlagAccusatory` | Sí: bucle completo con cliente de modelo falso y guiones (respuesta directa, dos herramientas, límite de pasos, inyección) | — | — | — | — | Sí en `ValidateCitations` |
| `mcpserver` | MEDIA | — | Sí: cliente del SDK de MCP lista seis herramientas y ejecuta una búsqueda; clave requerida | — | Sí: misma instantánea de esquemas que `toolset` | — | — | No |
| `httpapi` | MEDIA-ALTA | Sí: sobre de error, límite de tasa, redacción del token en registros | Sí: endpoints contra la base | — | Sí: respuestas validadas contra `api/openapi.yaml` (consumidores: interfaz, arnés, MCP) | Sí: `scripts/smoke.sh` | — | No |
| `snapshot` | MEDIA-ALTA | — | Sí: volcado sin nombres de representantes; restauración verifica hash | — | — | — | — | No |
| Interfaz web | MEDIA | Sí: formato de montos y fechas, componentes con lógica | — | Sí: US-1 (buscar), US-2 (perfil y coincidencias), XSS, accesibilidad | — | — | — | No |
| Arnés `radar_eval` (métricas) | MEDIA-ALTA | Sí: nDCG, recall, MRR contra valores calculados a mano; exactitud de ejecución con tolerancia | Sí: ejecución contra el servicio de compose con la muestra | — | — | — | Sí (hypothesis): nDCG ∈ [0, 1]; ranking ideal = 1; recall monótono en k | Sí |
| Arnés (contador de prueba) | ALTA | Sí: cuarta ejecución de prueba rechazada | — | — | — | — | — | Sí |
| Despliegue | MEDIA | — | — | — | — | Sí: `scripts/smoke.sh "$RADAR_DEMO_URL"` tras cada despliegue | — | — |

Omisiones deliberadas: sin pruebas de extremo a extremo para fichas, red y traza (pantallas de lectura; las cubre el contrato de la API); sin prueba de contrato entre módulos internos (se despliegan juntos); sin pruebas de propiedades en dominios finitos (variantes, códigos de error).

Regla de dependencias: PostgreSQL real en contenedor para todo lo que toca SQL; `httptest` con respuestas grabadas para la fuente y los proveedores; un cliente de modelo falso con guion (`llm.NewFake`) para `sqlqa` y `agent`. Los proveedores reales solo se llaman en la evaluación local (L4) y en la prueba de humo de la instancia pública.

## 2. Cobertura por criticidad

Go mide cobertura de sentencias, no de ramas; la cobertura es un umbral de alarma y la fuerza de las aserciones la mide la mutación en los núcleos de criticidad alta. Umbrales en `.testcoverage.yml` (por paquete) y comprobados con `go tool go-test-coverage --config=.testcoverage.yml`.

| Criticidad | Paquetes | Cobertura mínima | Mutación | Trazabilidad |
|---|---|---|---|---|
| ALTA | `internal/ingest` (privacidad), `internal/budget`, `internal/sqlqa` (guarda) | 90 % de sentencias | Obligatoria: `go tool gremlins unleash --threshold-efficacy 80 ./internal/<paquete>` al cerrar cada hito | Cada caso de abuso y cada criterio de aceptación con prueba nombrada |
| MEDIA-ALTA | `socrata`, `catalog`, `search`, `match`, `graph`, `toolset`, `agent`, `httpapi`, `snapshot`, `radar_eval` | 80 % | Solo en funciones puras (`RRF`, `Reasons`, `ValidateCitations`, métricas) cuando la cobertura pase de 80 % | Por criterio de aceptación |
| MEDIA | `platform`, `embed`, `llm`, `mcpserver`, interfaz web | 70 % | No | Por criterio de aceptación |

Una caída de más de 2 puntos respecto a `main` en un paquete falla el trabajo `unit`, aunque siga por encima del mínimo. Excluir un archivo exige una línea con el motivo en `.testcoverage.yml`.

Prohibido: pruebas sin aserción, pruebas solo de instantánea para lógica, marcas de prueba enfocada, esperas fijas de más de 100 ms, nombres de prueba con "y" (se parte en dos).

## 3. TDD

Obligatorio (rojo → verde → refactorizar, viendo fallar la prueba antes de escribir el código) en: `ingest` (privacidad y detector), `budget`, `sqlqa.Guard`, `search.RRF`, `match.Reasons`, `agent.ValidateCitations`, `toolset` (recorte y tokens) y las métricas del arnés. En esas tareas, el comando **Verificar** incluye la prueba nueva por nombre.

Orden dentro de una rebanada vertical: prueba de contrato (OpenAPI) → integración → unitaria → implementación. Corrección de errores: primero una prueba que lo reproduce.

## 4. Los cuatro niveles de validación

Comandos literales, desde la raíz, en bash. Las pruebas de integración leen `RADAR_TEST_DATABASE_URL` y, si no está definida, usan la base de compose `postgres://radar:radar@localhost:54329/radar?sslmode=disable` (puerto 54329 para no chocar con un PostgreSQL local en 5432). `go test -race` necesita cgo y un compilador de C; en Windows se usa Git Bash con MinGW o se omite `-race` en local (CI lo ejecuta siempre).

```bash
# L1 — sintaxis y estilo: tras cada cambio de archivo
test -z "$(gofmt -l .)" && go vet ./... && golangci-lint run \
  && pnpm --dir web lint && pnpm --dir web typecheck \
  && uv run --project eval ruff check eval && uv run --project eval ruff format --check eval \
  && uv run --project eval mypy eval/radar_eval

# L2 — pruebas unitarias: tras cada unidad de trabajo
go test -race -count=1 ./... && go test ./internal/archtest/... \
  && pnpm --dir web test --run && uv run --project eval pytest eval/tests -q

# L3 — integración: antes de dar una tarea por terminada
docker compose -f deploy/compose.yaml up -d --wait --build \
  && go test -tags integration -count=1 ./... \
  && scripts/smoke.sh http://localhost:8080

# L4 — dominio: antes de cerrar un hito
pnpm --dir web exec playwright test \
  && uv run --project eval python -m radar_eval.ci_gate --reference eval/results/reference-dev.json --max-drop 0.02 \
  && go tool govulncheck ./... && osv-scanner scan source --recursive . \
  && go tool gremlins unleash --threshold-efficacy 80 ./internal/ingest ./internal/budget ./internal/sqlqa
```

Mientras un componente no exista, su parte del comando se omite; la tarea que lo crea es la que la añade a este bloque y a `.github/workflows/ci.yml`. Antes de T-023, L4 ejecuta `radar_eval.ci_gate --smoke` en lugar de la comparación con la referencia.

## 5. Datos de prueba

- `testdata/socrata/*.json`: páginas grabadas de la API, ya sin documentos reales de personas naturales (se sustituyen por documentos sintéticos de 10 dígitos antes de versionarlas).
- `testdata/sample/*.ndjson.gz`: muestra transformada para compose y CI (unos 2.000 procesos, 5.000 contratos con persona jurídica, sus ofertas y proveedores), publicada bajo CC BY-SA 4.0 con la atribución en `testdata/sample/README.md`.
- El documento centinela `1012345678` solo aparece en `internal/ingest/testdata/` y la prueba centinela verifica que no llega a ningún almacenamiento.
