# ADR-0002: PostgreSQL con pgvector como única base de datos

## Estado
Aceptada — 2026-11-19

## Reversibilidad
- **Tipo de puerta:** de un solo sentido. Esquema, índices de texto y de vectores, grafo, trazas y tope de gasto viven en la misma base; mover cualquiera de ellos cambia el modelo de consistencia.
- **Costo de revertir:** 2 a 3 semanas para sacar los vectores a un almacén dedicado y reescribir `search`.
- **Señal para revisarla:** que el escenario de calidad 4 (p95 ≤ 1,5 s con ≤ 400 ms en la base sobre el corpus completo) no se cumpla en T-027 tras ajustar `hnsw.ef_search` y el número de candidatos.

## Contexto
El sistema guarda tablas relacionales (procesos, contratos, proveedores), texto con búsqueda léxica, vectores de 5,7 millones de textos, un grafo de aristas por llaves estructuradas y estado propio pequeño (perfiles, alertas, trazas, gasto diario). Una persona lo opera. La instancia pública debe caber en el plan gratuito de Neon: 1 GB por proyecto, 100 CU-hora al mes, suspensión tras 5 minutos sin uso **[V]** 2026-11-20, [neon.com/pricing](https://neon.com/pricing).

## Factores de decisión
* **Imprescindible:** una sola pieza que operar y respaldar.
* **Imprescindible:** que la instancia pública corra en una capa gratuita sin extensiones propietarias.
* **Imprescindible:** índice aproximado sobre vectores binarios y reordenamiento con media precisión (ADR-0003).
* **Deseable:** transacciones que cubran a la vez la fila de negocio y su clave de idempotencia.
* **Deseable:** un rol de solo lectura con permisos por esquema para la consulta estructurada (ADR-0005).

## Decisión
PostgreSQL 17 con la extensión pgvector, tanto en el laboratorio (imagen `pgvector/pgvector:pg17` fijada por digest) como en la instancia pública (Neon). Búsqueda léxica con `tsvector` y configuración `spanish` sobre texto sin tildes (`unaccent` envuelta en una función `IMMUTABLE`). Vectores en columnas `bit(1024)` con índice HNSW `bit_hamming_ops` y `halfvec(256)` sin índice, reordenadas por coseno. Grafo en la tabla `edge` con consultas recursivas acotadas a dos saltos (ADR-0006).

BM25 solo existe en el laboratorio, como fila de ablación. Se calcula con la extensión `pg_search` de ParadeDB en un perfil de compose aparte (`--profile bm25`), si convive con pgvector en las versiones fijadas; si no, ver Q-5 en [open-questions.md](../open-questions.md).

## Consecuencias
### Positivas
- Una consulta puede filtrar por departamento, modalidad y valor en la misma sentencia que expande los textos a documentos.
- Idempotencia con `INSERT ... ON CONFLICT` y claves en la misma transacción que el recurso.
- La salida es cualquier PostgreSQL con pgvector; nada depende de Neon.
### Negativas
- El índice HNSW de 5,7 M de vectores binarios ocupa memoria del propio proceso de PostgreSQL (estimado 0,73 GB más el grafo del índice, architecture.md §6).
- La búsqueda léxica nativa no es BM25: la variante `fts` usa `ts_rank_cd`, y la comparación con BM25 queda en el laboratorio.
### Riesgos
- Los filtros aplicados después del índice aproximado pueden dejar menos de 10 resultados. Mitigación: pedir 400 candidatos con `SET LOCAL hnsw.ef_search = 400` y, si la versión fijada lo soporta, `hnsw.iterative_scan` **[A]** (A-12, se confirma en T-011).
- Neon suspende el cómputo tras 5 minutos: la primera consulta paga el arranque (aceptado en el árbol de utilidad como (M, B)).
### Puntos de sensibilidad
- Tamaño de la porción pública (A-9, T-015) y prueba de tamaño ≤ 900 MB.
- Tiempo máximo por sentencia: 5 s general, 3 s en consulta estructurada (architecture.md §10).
### Puntos de compromiso
- Simplicidad operativa frente a latencia de la rama semántica a escala de millones; se acepta mientras el escenario 4 se cumpla.

## Alternativas consideradas
1. **PostgreSQL más Qdrant** — índice vectorial más rápido y con cuantización integrada, pero dos almacenes, dos respaldos y la unión con filtros hecha en la aplicación; no hay capa gratuita equivalente que aloje la porción y el servicio a la vez sin otro proveedor.
2. **OpenSearch o Elasticsearch** — BM25 real y vectores en una pieza, pero la memoria mínima de un nodo no cabe en ninguna capa gratuita y el autor no lo opera.
3. **SQLite con sqlite-vec** — un archivo, cero operación; pero la instancia pública necesitaría un disco persistente con el contenedor (contra escalar a cero) y no hay roles para aislar la consulta estructurada.
4. **DuckDB para análisis y PostgreSQL para el servicio** — mejor para agregaciones, pero duplica los datos y la consulta estructurada se ejecutaría contra una copia que puede ir por detrás.

## Notas de implementación
- Migraciones en `migrations/NNNN_<nombre>.sql`, embebidas con `migrations.FS` y aplicadas por `radar migrate`; solo hacia adelante (architecture.md §6).
- Prueba de aptitud de tamaño: `scripts/check-db-size.sh "$RADAR_DATABASE_URL" 900` falla si `pg_database_size` supera 900 MB.
- El rol de aplicación (`radar` en compose; el propietario de la base en Neon) escribe; el rol `radar_ro` solo tiene `USAGE` y `SELECT` sobre el esquema `qa` y el usuario `radar_qa` lo hereda (ADR-0005, T-031).
- La extensión `pg_search` no entra en la imagen por defecto ni en la instancia pública.
