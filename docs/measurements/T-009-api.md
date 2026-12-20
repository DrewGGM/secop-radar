# T-009 · Sonda de la API y carga de los textos de contratos

Fecha de la corrida medida: 2026-12-20, de 08:10:20 a 08:38:51 (hora de Bogotá). Conjunto `jbjy-vk9h` (Contratos Electrónicos de SECOP II) en <https://www.datos.gov.co>, sin token de aplicación (la cuota es la compartida por IP). Mide A-5 y A-6 ([prd.md](../prd.md)).

Comando: `radar ingest --dataset contracts --texts-only` contra `radar_t009`, una base recién migrada en el mismo PostgreSQL y borrada después de la medición, sin ejecuciones previas, para que la corrida empezara sin marca de agua y recorriera el conjunto entero. La base corría en el contenedor `db` de `deploy/compose.yaml` en el portátil del laboratorio; el cliente, en el mismo equipo, por una conexión doméstica.

## Resultado

A-5: verdadero (la API devolvió 50.000 filas en 115 de las 117 páginas pedidas de 50.000; las dos cortas son la última de cada fase).

A-6: verdadero (3.377 filas por segundo sostenidas, escrituras incluidas, frente al umbral de 200).

## Cifras

| Medida | Valor |
|---|---|
| Filas leídas | 5.774.294 |
| Contratos enlazados en `document_text` | 5.774.294 |
| Textos distintos en `indexed_text` (`SELECT count(*) FROM indexed_text` en `radar_t009`) | 3.121.463 |
| Duración total | 1.710 s (28 min 30 s) |
| Ritmo sostenido | 3.377 filas/s |
| Páginas | 117: 115 de 50.000 filas, una de 10.228 y una de 14.141 |
| Fase con fecha (`ultima_actualizacion` no nula, por fecha) | 3.760.153 filas en 76 páginas, unos 1.166 s (≈ 3.225 filas/s) |
| Fase sin fecha (por `id_contrato`) | 2.014.141 filas en 41 páginas, unos 544 s (≈ 3.702 filas/s) |
| Marca de agua final | 2026-12-18T00:07:52.837-05:00 |
| Tamaño de la base tras la carga (`pg_database_size` y `pg_total_relation_size('indexed_text')`) | 3.898 MB, de los que `indexed_text` con su índice GIN ocupa 2.752 MB |
| Una página de 50.000 filas con las cuatro columnas, en JSON | 30.985.462 bytes, 4,8 s (`curl` de la primera página de la fase con fecha, con el mismo `$select`, `$where`, `$order` y `$limit=50000`, misma fecha) |

La descarga suelta de una página tardó 4,8 s; en la corrida, cada página completa tomó en promedio unos 14,8 s entre pedirla, transformarla y escribirla, con la siguiente ya pedida mientras se escribe la anterior; la más lenta tardó 58,6 s, cerca del plazo de 60 s por página. Esta medición no separa cuánto pone la fuente y cuánto la escritura.

## Longitud del objeto del contrato

Percentiles por rango más cercano sobre las 5.774.294 filas; ninguna tenía el objeto vacío.

| | p10 | p50 | p90 | p99 |
|---|---|---|---|---|
| Caracteres | 126 | 235 | 403 | 500 |
| Palabras | 19 | 35 | 60 | 77 |

La fuente recorta `objeto_del_contrato` a 500 caracteres: el máximo es 500 y 116.987 contratos (2 %) tienen exactamente esa longitud (consulta `$select=max(length(objeto_del_contrato)), count(*)` con `$where=length(objeto_del_contrato) >= 500`, el mismo día). El p99 es ese tope, no la cola real de la distribución.

## Corridas anteriores

Las dos primeras cargas, del 2026-11-21 entre las 15:49 y las 16:13 (hora de Bogotá), quedaron en `ingest_run` de la base `radar` del laboratorio:

| Corrida | Estado | Filas | Duración | Ritmo |
|---|---|---|---|---|
| Primera | fallida: venció el plazo de 60 s por página mientras se decodificaba una respuesta (`context deadline exceeded`) | 3.977.068 | 961 s | ≈ 4.137 filas/s |
| Segunda, desde la marca de agua de la primera | exitosa | 2.050.160 | 438 s | ≈ 4.683 filas/s |

La falla de la primera es el caso de Q-13: la segunda corrida retomó la fase con fecha desde la marca de agua y volvió a leer completa la fase sin fecha. La corrida del 2026-12-20 no tuvo cortes.
