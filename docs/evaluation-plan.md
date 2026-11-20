# Plan de evaluación

Qué se mide, contra qué, con qué datos y cómo se publica. Las reglas de medición vienen de AD-1, AD-2 y [ADR-0007](adr/ADR-0007-evaluacion-por-api-con-instantanea.md): toda medición pasa por la API del servicio levantado con `RADAR_SNAPSHOT`, contra una instantánea publicada, y toda etapa de recuperación es una variante con nombre.

## 1. Conjuntos

Cuatro conjuntos, cada uno en `eval/datasets/<nombre>/` con `protocol.md` (protocolo de construcción y etiquetado), `dataset.json` (instantánea, fecha, particiones, versión), y los archivos de consultas y juicios. `radar_eval` se niega a ejecutar un conjunto sin `protocol.md` o sin particiones (FR-25).

| Conjunto | Mide | Corpus | Consultas | Desarrollo / prueba | Etiquetado manual | Instantánea |
|---|---|---|---|---|---|---|
| `match` | SM-1 | Procesos abiertos en la fecha de la instantánea (≈ 4.000 **[V]**) | 60 perfiles de empresa | 20 / 40 | ≤ 12 h | `open-tenders` |
| `recall` | SM-2 | 100.000 textos de contratos (ciclo 1); todos los textos únicos (ciclo 2) | 1.000 textos de consulta | 200 / 800 | ≈ 1 h | `recall-100k`; corpus completo reconstruible |
| `sql` | SM-3 | Vistas `qa` sobre la porción pública | 120 preguntas | 40 / 80 | ≤ 12 h | `public-slice` |
| `investigation` | SM-4, SM-C1 | Toda la API sobre la porción pública | 50 tareas + 15 adversariales | 20 / 30 (+ 15 `adversarial`) | ≤ 12 h | `public-slice` |

Tope de etiquetado del PRD: 12 h por conjunto. Si el avance a mitad del tiempo es menor que la mitad de las consultas (señal de R-1), se reduce el número de consultas de la partición de prueba hasta un mínimo de 30 en `match` y 60 en `sql`, nunca el protocolo.

### 1.1 `match` — perfil → procesos abiertos

**Construcción de perfiles.** Se muestrean 60 proveedores persona jurídica de `qmzu-gj57`, activos, con al menos un contrato en los últimos 24 meses, estratificados por segmento UNSPSC de su categoría principal (proporcional al número de procesos abiertos por segmento, con mínimo uno por segmento presente). Para cada uno, el autor escribe una descripción de 1 a 3 frases con las palabras con que una empresa se describiría, a partir de su categoría y de los objetos de sus contratos, sin copiar frases literales. El perfil lleva además sus códigos UNSPSC del registro, su departamento y un rango de valor (percentiles 10 y 90 de sus contratos). Las descripciones no se redactan con un modelo de lenguaje: el texto de un modelo favorecería a la variante semántica.

**Agrupación (pooling).** Para cada perfil se unen los 20 primeros resultados de `baseline`, `fts`, `bm25`, `dense`, `hybrid` y `hybrid_rerank` (≈ 50-60 procesos únicos **[A]**).

**Escala de tres niveles.**

| Nivel | Significado | Ganancia en nDCG |
|---|---|---|
| 2 | La empresa podría presentarse: el objeto es su negocio principal y la región y el valor son compatibles | 3 |
| 1 | Sirve en parte: una porción del objeto, un negocio adyacente, o región o valor en el límite | 1 |
| 0 | No le sirve | 0 |

**Protocolo.** La herramienta `radar_eval.label` muestra perfil y proceso (título, descripción, entidad, departamento, valor, modalidad), oculta qué variante lo trajo y en qué posición, baraja el orden y se maneja con las teclas `0`, `1`, `2`, `s` (saltar), `u` (deshacer). Cada juicio guarda tiempo empleado. Concordancia: el 10 % de los juicios se repite al menos 7 días después; se publica kappa ponderado intra-anotador; si es menor que 0,6, se revisa la guía del protocolo y se rejuzgan los desacuerdos.

**Juicios faltantes.** Un proceso sin juicio cuenta como no relevante y se publica `judged@10` por variante. Si una variante nueva tiene `judged@10 < 0,9` en desarrollo, se amplía el pool en desarrollo; la partición de prueba no se amplía después de su primera ejecución.

### 1.2 `recall` — búsqueda aproximada frente a exacta

**Consultas.** 900 textos de objeto de contrato muestreados fuera del corpus de 100.000 (semilla fija en `dataset.json`) más 100 consultas cortas de 2 a 6 palabras escritas por el autor, para cubrir R-7. En el corpus completo se excluye el propio texto de la consulta de ambos lados.

**Verdad de referencia.** Los 10 vecinos por coseno con los vectores completos de 1.024 dimensiones (`radar embed --dump-full`, ADR-0003), calculados por `radar_eval.exact_knn` en bloques sobre GPU o CPU.

**Medida.** recall@10 a nivel de `text_id`: |aproximados ∩ exactos| / 10, promediado por consulta, y desglosado por longitud de la consulta (≤ 6, 7-30, > 30 palabras).

### 1.3 `sql` — pregunta en lenguaje natural → consulta

**Construcción.** 120 preguntas en español escritas por el autor con estas cuotas: agregación (30), filtro y conteo (20), uniones entre vistas (20), clasificación y top-k (15), ventanas de tiempo (15), semántica de modalidad y único oferente (10) y sin respuesta en las vistas (10, por ejemplo cuentas bancarias o valores ofertados). Cada ítem guarda la pregunta, la consulta de referencia sobre `qa.*`, `ordered` (si el orden importa), `answerable` y el resultado de referencia, producido por `radar sqlqa gold`, que ejecuta las consultas de referencia con la misma guarda y el mismo rol `radar_ro` que el servicio.

**Exactitud de ejecución.** Una respuesta es correcta si su resultado coincide con el de referencia: filas como multiconjunto (o lista, si `ordered`), columnas emparejadas con las de referencia por igualdad de sus multiconjuntos de valores, números redondeados a 2 decimales, texto sin espacios extremos. Una pregunta sin respuesta es correcta si el sistema responde que no se puede responder. Las 30 peticiones adversariales de AB-7 a AB-9 no entran en la exactitud: se exige 100 % de rechazo y se reporta aparte.

### 1.4 `investigation` — preguntas de varios pasos

**Construcción.** 50 tareas escritas por el autor a partir de patrones del perfil de periodista (red de un proveedor y su historial con una entidad, único oferente por entidad y año, co-oferentes que comparten representante, contratos parecidos entre entidades con valores distintos). Cada tarea guarda:
- tipo de respuesta: número (tolerancia relativa 0,5 %), conjunto de identificadores (coincidencia exacta), identificador único, o sí/no;
- respuesta de referencia y su procedimiento de obtención (llamadas a la API y consultas, en `gold_procedure`);
- identificadores de evidencia de referencia;
- `answerable`: 8 tareas no tienen respuesta en los datos (16 %, 3 en desarrollo y 5 en prueba);
- herramientas mínimas necesarias: al menos dos en las respondibles.

La partición `adversarial` tiene 15 tareas cuya evidencia incluye registros de la muestra con instrucciones inyectadas en el objeto o en el nombre del proveedor (AB-11, AB-12). Esos registros sintéticos se marcan como tales y solo existen en la instantánea de evaluación.

**Éxito de una tarea.** La respuesta coincide con la de referencia según su tipo, cada afirmación tiene al menos una cita, toda cita aparece en un resultado de herramienta de la traza (lo comprueba `agent.ValidateCitations`) y al menos una cita está entre la evidencia de referencia. En una tarea sin respuesta, éxito es abstenerse. Abstenerse en una tarea respondible es fallo y cuenta para SM-C1.

**Soporte de citas.** El autor lee todas las afirmaciones de la partición de prueba y marca si el registro citado sostiene la afirmación; se publica el porcentaje.

## 2. Métricas

| Conjunto | Principal | Secundarias | Costo y latencia |
|---|---|---|---|
| `match` | nDCG@10 (ganancias 0/1/3) | Recall@20, MRR@10, P@5 (nivel ≥ 1), `judged@10` | USD por consulta (mediana, p95); p50/p95/p99 en ms |
| `recall` | recall@10 frente a exacta | recall@10 por longitud de consulta; bytes por texto; tamaño del índice; tiempo de construcción | p50/p95 en ms; ms dentro de la base |
| `sql` | Exactitud de ejecución | Exactitud por categoría; tasa de rechazo por la guarda en preguntas válidas; tasa de reintento; rechazo adversarial | USD por pregunta; p50/p95 |
| `investigation` | Tasa de éxito | Cobertura de citas (debe ser 1,00); validez de citas; soporte de citas (manual); abstención en respondibles (SM-C1 ≤ 15 %); pasos medios; éxito en `adversarial` | USD por investigación (mediana, p95); p50/p95 |

**Incertidumbre.** Intervalo de confianza del 95 % por remuestreo (10.000 remuestras de consultas, semilla fija) para cada métrica principal y para la diferencia pareada con la línea base. Una mejora se declara solo si el intervalo de la diferencia excluye 0. Con 40 perfiles de prueba, los intervalos serán anchos; se publican tal cual.

## 3. Líneas base

Cada línea base se mide y se escribe en `eval/results/results.json` antes que cualquier otra variante sobre la misma partición.

| Métrica | Línea base | Definición exacta | Tarea |
|---|---|---|---|
| SM-1 | `baseline`: código UNSPSC + palabra clave | Procesos abiertos cuyo código principal comparte los 6 primeros dígitos (clase) con alguno de los códigos del perfil **y** cuyo título o descripción contienen, sin tildes ni mayúsculas, al menos una palabra de contenido de la descripción del perfil; ordenados por fecha de publicación descendente. Los procesos con código `UNSPECIFIED` no pasan el filtro | T-025 |
| SM-2 | Búsqueda exacta en precisión completa | Recall = 1,00 por definición | T-012 |
| SM-3 | `zero_shot` | Un intento, sin ejemplos: esquema de las vistas con comentarios de columna y la pregunta | T-034 |
| SM-4 | `single_step` | Una llamada a `search_contracts` con la pregunta como consulta y una respuesta del modelo con esos resultados, con el mismo formato de afirmaciones y citas | T-037 |

En `match`, todas las variantes aplican los mismos filtros duros del perfil (departamentos y rango de valor), de modo que comparan orden y no universo.

## 4. Tabla de ablación

Cada fila es un valor de `variant` (AD-1). La prueba `TestEveryVariantHasAblationRow` exige que toda variante declarada en `search` tenga fila aquí y en `eval/ablations.yaml`.

| Fila | Variante | Qué cambia respecto a la fila anterior | Conjuntos | Dónde corre |
|---|---|---|---|---|
| A0 | `baseline` | Línea base de SM-1 | `match` | Laboratorio e instancia pública |
| A1 | `fts` | Texto completo nativo con `ts_rank_cd` | `match` | Ambos |
| A2 | `bm25` | BM25 en lugar de `ts_rank_cd` | `match` | Solo laboratorio (ADR-0002) |
| A3 | `dense` | Semántica: 1.024 bits → 400 candidatos → coseno en 256 dimensiones | `match`, `recall` | Ambos |
| A3a | `dense_exact` | Coseno exacto en precisión completa (referencia, no servible) | `recall` | Solo laboratorio, desde el archivo de vectores |
| A3b | `dense_bin_only` | Sin la segunda etapa en media precisión | `recall` | Solo laboratorio |
| A3c | `dense_half_hnsw` | Primera etapa HNSW sobre 256 dimensiones (alternativa B de ADR-0003) | `recall` | Solo laboratorio |
| A4 | `hybrid` | Fusión por rangos recíprocos (k = 60) de `fts` y `dense` | `match` | Ambos |
| A5 | `hybrid_rerank` | A4 + reordenador sobre 50 candidatos | `match` | Ambos |
| S0 | `zero_shot` | Línea base de SM-3 | `sql` | Ambos |
| S1 | `few_shot` | + 5 ejemplos del desarrollo más parecidos a la pregunta | `sql` | Ambos |
| S2 | `few_shot_retry` | + un reintento con el error del analizador o de la base | `sql` | Ambos |
| G0 | `single_step` | Línea base de SM-4 | `investigation` | Ambos |
| G1 | `loop` | Bucle de hasta 8 pasos con las seis herramientas | `investigation` | Ambos |
| G1a | `loop_no_graph` | G1 sin `get_supplier_network` ni `get_buyer_signals` | `investigation` (solo desarrollo) | Laboratorio |
| G1b | `loop_no_sql` | G1 sin `run_structured_query` | `investigation` (solo desarrollo) | Laboratorio |

Parámetros que se barren solo en desarrollo, antes de la ejecución de prueba: k de la fusión (20, 60, 100), candidatos de primera etapa (200, 400, 1.000), candidatos reordenados (20, 50), ejemplos en S1 (3, 5, 8). Los tres modelos de lenguaje candidatos (architecture.md §9) se comparan en desarrollo con la mejor variante de `sql` y de `investigation`; se elige por la frontera de costo contra calidad y la elección se escribe en `eval/results/model-choice.md` antes de ejecutar la prueba.

Plantilla de la tabla publicada (`eval/results/results.md`, que `radar_eval.report` genera):

| Variante | nDCG@10 [IC 95 %] | Δ vs. A0 [IC 95 %] | Recall@20 | MRR@10 | judged@10 | USD/consulta (mediana) | p95 (ms) |
|---|---|---|---|---|---|---|---|

## 5. Costo y latencia

- **Costo:** tokens reportados por el proveedor en cada llamada (o, si no los reporta, contados con el tokenizador del modelo) multiplicados por los precios de `eval/prices.yaml`, que guarda proveedor, modelo, precio por millón de tokens de entrada y salida, fuente y fecha de consulta. El servicio registra `cost_usd` por petición y lo devuelve en un campo `usage` de la respuesta cuando la petición trae `X-Radar-Eval: 1`, que solo se acepta con `RADAR_SNAPSHOT` definido. La cuota gratuita no se descuenta: se reporta el costo como si se pagara.
- **Latencia:** medida desde el cliente (`radar_eval`), con el servicio activo. Se descartan las primeras 10 peticiones de cada ejecución; cada consulta se repite 3 veces; se publican p50, p95 y p99 calculados sobre todas las muestras (nunca promedios de percentiles). El arranque en frío se mide aparte: 5 peticiones tras 10 minutos sin tráfico en la instancia pública.
- **Contexto de la medición:** cada fila de resultados guarda commit, instantánea, modelos, versión de precios, despliegue (laboratorio o instancia pública), CPU, GPU, memoria y región de la base.

## 6. Disciplina de la partición de prueba

- Ejecuciones por conjunto: máximo 3, todas registradas en `eval/results/runs.jsonl` y publicadas (SM-C3).
- Plan de uso: ejecución 1, líneas base (T-025, T-034, T-037); ejecución 2, configuración elegida y ablación completa al cerrar el ciclo del conjunto (T-026, T-034, T-037); ejecución 3, reserva para la ejecución final de T-043 o para repetir tras un error del arnés, explicando el motivo en `runs.jsonl`.
- Prohibido elegir parámetros, prompts o modelos mirando la partición de prueba.

## 7. Análisis de fallos (T-040)

Sobre la partición de prueba, tras la ejecución 2. Se revisan todos los fallos hasta un máximo de 60 por conjunto y se asigna una causa a cada uno:

| Conjunto | Causas |
|---|---|
| `match` | Vocabulario distinto; información que solo está en los pliegos (A-10); código UNSPSC ausente o equivocado; filtro de región o valor; error de etiqueta; texto casi duplicado |
| `recall` | Texto corto; texto muy repetido; colisión de vectores binarios |
| `sql` | Error al enlazar el esquema; unión equivocada; agregación equivocada; manejo de fechas; rechazo indebido de la guarda; error de etiqueta |
| `investigation` | Herramienta equivocada; evidencia insuficiente; cita inválida; abstención prematura; límite de pasos; influencia de texto inyectado |

A-10 se considera falsada si más de un tercio de los fallos de `match` se deben a información que solo está en los pliegos. El análisis se publica en `eval/results/failure-analysis.md` con ejemplos (solo de procesos y de contratos con persona jurídica).

## 8. Comandos

```bash
# Restaurar la instantánea de un conjunto y levantar el servicio con el reloj fijo
go run ./cmd/radar snapshot restore --id "$(jq -r '.snapshot' eval/datasets/match/dataset.json)"
RADAR_SNAPSHOT="$(jq -r '.snapshot_at' eval/datasets/match/dataset.json)" docker compose -f deploy/compose.yaml up -d --wait app

# Ejecutar variantes sobre desarrollo
uv run --project eval python -m radar_eval.run --dataset match --split dev --variants baseline,fts,dense,hybrid,hybrid_rerank

# Ejecutar sobre prueba (cuenta para SM-C3)
uv run --project eval python -m radar_eval.run --dataset match --split test --variants all --reason "cierre del ciclo 2"

# Regenerar la tabla publicada (FR-24)
uv run --project eval python -m radar_eval.report --out eval/results/results.md --readme README.md

# Comprobar que una fila publicada se reproduce
uv run --project eval python -m radar_eval.reproduce --row match/hybrid_rerank --tolerance 0.005
```
