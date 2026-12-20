# Protocolo del conjunto `recall`

Mide SM-2: cuánto de la búsqueda exacta conserva la búsqueda aproximada de [ADR-0003](../../../docs/adr/ADR-0003-embeddings-y-cuantizacion.md), como recall@10 a nivel de `text_id` ([evaluation-plan.md §1.2](../../../docs/evaluation-plan.md)). Fuente de los textos: Portal de Datos Abiertos www.datos.gov.co, CC BY-SA 4.0.

## Corpus

- **`100k` (ciclo 1).** Los 100.000 primeros textos de contratos por `text_id` de la base del laboratorio del 2026-12-20, que es el orden de un hash y no favorece contratos viejos ni nuevos. El último es `0837d4d2…f71731` ([dataset.json](dataset.json)). Es la base `radar_t011` de [T-011](../../../docs/measurements/T-011-textos.md), vectorizada con `radar embed --provider tei --dump-full <archivo>` (ese archivo se escribió antes de que existiera la cabecera `radarf16` y se le antepuso después). La instantánea que lo reproduce sin la base del laboratorio, `recall-100k`, se publica en T-015; hasta entonces las cifras solo se repiten en el laboratorio.
- **`full` (ciclo 2, T-027).** Todos los textos únicos de contratos. Como las consultas muestreadas salen de ese mismo corpus, el texto de cada consulta se excluye de los dos lados. `radar_eval.recall` todavía no lo acepta: `radar embed --dump-full` vuelca también los textos de procesos, que la búsqueda de contratos nunca devuelve, y la referencia exacta los contaría.

## Consultas

Dos fuentes, con las cuotas de `dataset.json`. Toda consulta cumple lo que comprueba `datasets check`: identificador único, hasta 500 caracteres (el máximo que admite `q` en la API), y el texto ya normalizado como lo deja `search.NormalizeText` (minúsculas y espacios simples, sin espacios en los extremos ni signos repetidos seguidos), para que el servicio y la referencia exacta vectoricen la misma cadena.

### `sampled`: 900 textos de objeto de contrato (`s001` a `s900`)

Muestreados de los textos de contratos que no están en el corpus de 100.000, en el orden de un hash con la semilla de `dataset.json` (`recall-v1`), sin los que mencionan una cédula o un número de documento sustituido (`[doc]`): esos textos nombran a una persona natural junto a su documento, y el conjunto se publica en el repositorio. Consulta exacta sobre la base `radar` del laboratorio, del 2026-12-20:

```sql
SELECT encode(it.text_id, 'hex'), it.body
FROM indexed_text it
WHERE it.text_id > '\x0837d4d2a09935ce229aec4bc28e5b57d694e818826e463a81bdedbb72f71731'::bytea
  AND EXISTS (SELECT 1 FROM document_text d WHERE d.text_id = it.text_id AND d.doc_kind = 'contract')
  AND it.body !~ '\[doc\]|c[eé]dula'
ORDER BY sha256(convert_to('recall-v1:', 'UTF8') || it.text_id)
LIMIT 900;
```

Los textos vienen de `indexed_text`, ya normalizados y con los números de documento sustituidos en la ingesta por `[DOC]`, que la normalización deja en `[doc]`, ([ADR-0004](../../../docs/adr/ADR-0004-privacidad-por-construccion.md)). El filtro no garantiza que ningún texto nombre a una persona natural sin su documento; hasta que T-014 clasifique a los proveedores, el conjunto no puede limitarse a contratos con persona jurídica como la porción pública (Q-9). Los 257 de más de 500 caracteres se cortan en el último espacio antes del carácter 501; `source_text_id` guarda el `text_id` del texto original.

### `short`: 100 consultas cortas (`c001` a `c100`), pendientes

Las escribe el autor, para cubrir R-7 (los textos cortos binarizados pueden colisionar). No hay ninguna todavía, así que el conjunto está incompleto: la partición de prueba no se ejecuta hasta que estén las 100 (`recall --split test` hace la misma comprobación que `datasets check --require-complete`).

Reglas para escribirlas:

1. De 2 a 6 palabras, como las escribiría quien busca contratos («mantenimiento de vías», «compra de computadores portátiles», «interventoría de obra»).
2. Repartidas entre sectores de la contratación pública (obra, salud, educación, tecnología, servicios profesionales, suministros, transporte, alimentación, seguridad, ambiente), sin más de 15 de un mismo sector.
3. Escritas a mano, sin un modelo de lenguaje y sin copiar frases del corpus.
4. Escritas todas antes de mirar un resultado de búsqueda; no se cambian después de la primera ejecución.
5. En minúsculas, con tildes si las lleva la palabra, una línea por consulta en `queries.jsonl`: `{"id": "c001", "source": "short", "text": "mantenimiento de vías"}`.

Al terminar: `uv run --project eval python -m radar_eval.datasets split recall` y `uv run --project eval python -m radar_eval.datasets check recall --require-complete`.

## Particiones

200 de desarrollo y 800 de prueba, en la misma proporción en cada fuente (180 y 720 de `sampled`, 20 y 80 de `short`). Dentro de cada fuente, las consultas se ordenan por `sha256("<semilla>:<id>")` y las primeras van a desarrollo. Una fuente solo se reparte cuando tiene todas sus consultas, así que escribir las cortas no mueve ninguna muestreada. `datasets check` falla si las particiones no son las que da la semilla o si una consulta está en las dos.

## Verdad de referencia

Los 10 textos más cercanos por coseno con los vectores completos de 1.024 dimensiones en media precisión del archivo de `--dump-full`, calculados por `radar_eval.exact_knn` en bloques sobre la CPU. El vector de cada consulta lo pide el arnés al mismo servidor TEI, una consulta por llamada como el servicio, que debe servir el modelo de ADR-0003, y con la instrucción de consulta del servicio (`internal/embed/embedder.go`, igualdad comprobada por una prueba): es la única llamada que no pasa por la API ([ADR-0007](../../../docs/adr/ADR-0007-evaluacion-por-api-con-instantanea.md), punto 4), porque el servicio no guarda vectores completos. Un vector nulo no entra en la referencia, como tampoco en la búsqueda; los empates se rompen por `text_id`, como en el servicio.

## Medida

`GET /v1/contracts?variant=<variante>&limit=100`, leyendo páginas hasta reunir 10 `text_id` distintos (los contratos de un mismo texto llegan juntos). recall@10 = |aproximados ∩ exactos| / 10, promediado por consulta, con intervalo del 95 % por remuestreo (10.000 remuestras, semilla fija) y desglose por longitud de la consulta (≤ 6, 7-30, > 30 palabras). Cada consulta se repite 3 veces; la primera respuesta es la que se puntúa y la latencia de la primera página de cada repetición es una muestra, tras 10 peticiones de calentamiento. Si un texto devuelto no está en el archivo de vectores, el servicio no sirve ese corpus y la ejecución se detiene. Si el tope de 1.000 resultados del cursor llega antes de reunir 10 textos, la consulta no se puntúa y se cuenta en `capped`, porque los textos que faltan no son fallos de la búsqueda. Una consulta cuyos resultados se acaban antes de 10 textos se puntúa con los que trajo y se cuenta en `exhausted`.

## Ejecución

```bash
set -a; . ./.env; set +a
docker compose -f deploy/compose.yaml --profile gpu up -d --wait tei
RADAR_DATABASE_URL=<base del corpus> RADAR_EMBED_PROVIDER=tei RADAR_DEPLOYMENT=lab go run ./cmd/radar serve
export RADAR_EVAL_VECTORS=<archivo de --dump-full> RADAR_EVAL_API_URL=http://localhost:8080
uv run --project eval python -m radar_eval.recall --dataset recall --split dev --corpus 100k --record --reason "<motivo>"
uv run --project eval python -m radar_eval.recall --dataset recall --split test --corpus 100k --record --reason "<motivo>"
```

`dense_half_hnsw` necesita en la base de medición el índice `CREATE INDEX ON indexed_text USING hnsw (emb_half halfvec_cosine_ops)`, que la migración no crea (Q-35). Entre los dos comandos se hace commit de `results.json` y `runs.jsonl`. La partición de prueba admite tres ejecuciones, con el conjunto completo, un motivo y el árbol de trabajo sin cambios; cada una se registra en `eval/results/runs.jsonl` justo antes de medir, con la huella SHA-256 de `dataset.json` y `queries.jsonl`, y su fila de `results.json` lleva su número de ejecución. Nada se ajusta mirándola. El archivo de vectores no se versiona ni se publica, y se borra cuando ya no hace falta para medir.
