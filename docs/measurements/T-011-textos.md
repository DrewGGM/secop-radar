# T-011 · Textos únicos de contratos, tamaño de los vectores y búsqueda semántica

Fecha: 2026-12-20. Confirma A-12 ([prd.md](../prd.md)) y mide lo que [architecture.md §6](../architecture.md) deja para esta tarea: cuántos textos únicos tienen los contratos y cuánto ocupan en disco los vectores y el índice de [ADR-0003](../adr/ADR-0003-embeddings-y-cuantizacion.md).

## Resultado

A-12: verdadero. La migración `0003_vectors.sql` (`bit(1024)`, `halfvec(256)` e índice HNSW `bit_hamming_ops`) se aplica en la versión fijada: pgvector 0.8.7 sobre PostgreSQL 17.12, imagen `pgvector/pgvector:pg17` fijada por digest en `deploy/compose.yaml`. Se aplicó a la base `radar` del laboratorio (3.098.330 textos, 4,8 s con la creación del índice sobre la columna vacía) y a cada base nueva de las pruebas de integración.

Los contratos tienen 3.093.687 textos distintos para 5.727.227 filas (54,0 %). Los vectores ocupan 656 bytes por texto en disco y el índice HNSW 434 bytes por texto, medidos sobre 100.000 textos.

## Textos únicos frente a filas

Base `radar` del laboratorio, con los textos de contratos cargados por T-009 ([T-009-api.md](T-009-api.md)).

| Medida | Valor |
|---|---|
| Contratos con texto (`document_text`, `doc_kind = 'contract'`) | 5.727.227 |
| Textos distintos de contratos | 3.093.687 (54,0 % de las filas) |
| Textos de un solo contrato | 2.530.046 |
| Textos de 2 a 10 contratos | 522.732 |
| Textos de más de 10 contratos | 40.909, que cubren 1.607.944 contratos (28 %) |
| Contratos del texto más repetido | 10.348 |
| Textos que comparten un proceso y un contrato | 169 |
| Filas de `indexed_text` | 3.098.330, ninguna sin documento |

El dimensionamiento de [architecture.md §6](../architecture.md) usaba el peor caso, un texto por documento (5,72 M); el corpus real de vectores tiene 3,09 M de textos.

## Tamaño de los vectores y del índice

Medido en una base temporal del laboratorio, `radar_t011`, con los primeros 100.000 textos de contratos por `text_id` (el orden del hash, que no favorece contratos viejos ni nuevos) y sus 183.581 contratos, vectorizados con `radar embed --provider tei --batch 256 --dump-full <ruta fuera del repositorio>`.

| Medida | Valor |
|---|---|
| `emb_bin` | 136 bytes por texto (128 de datos y 8 de cabecera); 13,6 MB |
| `emb_half` | 520 bytes por texto (512 de datos y 8 de cabecera); 52,0 MB |
| Vectores por texto | 656 bytes en disco (640 de datos, el presupuesto de SM-2) |
| Índice HNSW `indexed_text_emb_bin_idx` (m = 16, ef_construction = 64, los valores por omisión) | 43,4 MB, 434 bytes por texto |
| Tabla `indexed_text` con texto, `tsv` y vectores, tras `VACUUM FULL` | 149 MB; 209 MB con índices y TOAST |
| Archivo de `--dump-full` | 208 MB (100.000 registros de 32 + 2.048 bytes; la cabecera de 8 bytes se añadió después de esta carga) |

Extrapolación lineal a los 3.093.687 textos de contratos **[C]**: 2,03 GB de vectores y 1,34 GB de índice. La memoria del índice supera los 0,73 GB que estima [architecture.md §6](../architecture.md), que contaba solo los bits: el grafo añade unos 300 bytes por texto.

### Construcción

| Medida | Valor |
|---|---|
| `radar embed` sobre los 100.000 textos, de punta a punta | 632 s, 158 textos/s: vectorización en TEI, cuantización, escritura e inserción en el índice HNSW, que se mantiene a cada lote |
| Reconstrucción del índice con `CREATE INDEX` | 16,3 s con `maintenance_work_mem` de 64 MB; el grafo dejó de caber en memoria tras unas 77.600 tuplas |

Para el corpus completo, un grafo en memoria necesitaría unos 2,5 GiB de `maintenance_work_mem` **[C]** (64 MiB por 77.600 tuplas), dos tercios de los 3,8 GiB que Docker Desktop da hoy a todos los contenedores; T-027 decide si construye el índice al final o lo mantiene por lotes.

Equipo y GPU como en [T-010-embeddings.md](T-010-embeddings.md) (RTX 5060 Laptop, TEI 1.10.1, `Qwen/Qwen3-Embedding-0.6B` en la revisión fijada). La GPU no estaba compartida: antes de arrancar TEI `nvidia-smi` no mostraba ningún proceso de cómputo y los 1.519 MiB en uso eran el escritorio. Durante la carga, la memoria llegó a 3.650 MiB y el uso medio fue 50,7 % en 44 muestras cada 15 s: el resto del tiempo la GPU esperaba la escritura en la base.

## Búsqueda por `GET /v1/contracts`

Servidor del laboratorio (`RADAR_DEPLOYMENT=lab`, `RADAR_EMBED_PROVIDER=tei`) sobre `radar_t011`, cinco consultas cortas, una petición de calentamiento y una medida por consulta. El tiempo es el total de `curl` e incluye vectorizar la consulta en TEI.

| Variante | Tiempo por consulta |
|---|---|
| `dense` | 49 a 179 ms |
| `dense_bin_only` | 38 a 74 ms |
| `dense_half_hnsw` | 148 a 200 ms, recorrido secuencial (Q-35) |
| `fts` | 5 a 12 ms |

Las 20 peticiones de `dense` y `dense_bin_only` sumaron 20 lecturas del índice HNSW (`pg_stat_user_indexes.idx_scan`). Cada respuesta trajo 20 contratos. Que el recorrido del índice siga cuando el filtro de contratos descarta candidatos (`hnsw.iterative_scan`) lo prueba `TestDenseKeepsScanningPastTenderTexts`: sin ese ajuste, 600 textos de procesos más cercanos que cualquier contrato dejan la respuesta vacía.

### Rama léxica sobre el corpus completo

Servidor sobre la base `radar` (3,1 M de textos), sin proveedor de embeddings. «Primera» es la primera petición tras las de otras consultas; «mediana» es la mediana de tres peticiones seguidas, con la caché ya caliente.

| Consulta | Textos que coinciden | Primera | Mediana |
|---|---|---|---|
| mantenimiento de vias | 8.760 | 0,02 s | 0,05 s |
| suministro de papeleria | 6.708 | 0,11 s | 0,04 s |
| prestacion de servicios profesionales de abogado | 41.648 | 2,01 s | 0,29 s |
| compra de computadores portatiles | 73 | 0,06 s | 0,03 s |
| alimentacion escolar | 16.378 | 0,87 s | 0,06 s |
| prestacion de servicios | 1.190.705 | 503 a los 5 s | 2,87 s |
| contrato | 441.018 | 2,39 s | 2,77 s |

La primera versión comprobaba que cada texto que coincide fuera de un contrato antes de ordenar, con una lectura aleatoria del índice de `document_text` por texto: «alimentacion escolar» tardaba 11,1 s en `EXPLAIN ANALYZE`, con 37.707 bloques leídos del disco. La consulta actual ordena primero y comprueba solo los mejores hasta llenar la página: 0,21 s en `EXPLAIN ANALYZE` justo después, con la caché que dejó la anterior; la tabla de arriba la mide de nuevo por la API. Un cursor no llega más allá de los primeros 1.000 resultados (`maxOffset`), para que un cursor falsificado no obligue a comprobar todas las coincidencias. Las consultas que coinciden con más de un millón de textos siguen pasando del plazo de 5 s con la caché fría (Q-36).
