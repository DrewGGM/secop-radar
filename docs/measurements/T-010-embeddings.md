# T-010 · Rendimiento y equivalencia de los embeddings

Fecha: 2026-12-20. Mide A-2 ([prd.md](../prd.md)); A-3 queda pendiente (Q-34). Resuelve Q-10 ([open-questions.md](../open-questions.md)) con [ADR-0003](../adr/ADR-0003-embeddings-y-cuantizacion.md).

## Resultado

A-2: verdadero (218 textos por segundo con el servidor local, frente al umbral de 200).

A-3: sin medir (Q-34). `radar embed bench --compare 200` necesita una cuenta de Cloudflare con `RADAR_CF_ACCOUNT_ID` y `RADAR_CF_API_TOKEN`, y el proyecto todavía no la tiene. El adaptador de Workers AI está probado contra un servidor simulado (`internal/embed/embed_test.go`), no contra el servicio real. Mientras A-3 no se mida, que los vectores locales y los de Workers AI compartan espacio sigue siendo un supuesto de ADR-0003.

## Equipo

| | |
|---|---|
| GPU | NVIDIA GeForce RTX 5060 Laptop, 8 GB, controlador 621.24 |
| CPU y memoria | AMD Ryzen 7 260, 31 GB; Docker Desktop sobre WSL 2 con 16 CPU y 4 GB |
| Servidor | Text Embeddings Inference 1.10.1, imagen `120-1.10` (Blackwell 12.0) fijada por digest en `deploy/compose.yaml`, perfil `gpu`, modelo `FlashQwen3` en CUDA, `float16` (`model_dtype` de `/info`), `max_batch_tokens` 16.384 |
| Modelo | `Qwen/Qwen3-Embedding-0.6B`, revisión `97b0c614be4d77ee51c0cef4e5f07c00f9eb65b3`, 1.024 dimensiones |

La GPU no estaba compartida con otro cómputo: antes de la prueba `nvidia-smi` no mostraba otro proceso de cómputo, y los 2.853 MiB en uso eran el escritorio (unos 1.540 MiB antes de arrancar TEI) y TEI con el modelo cargado.

## A-2: ritmo local

Comando: `radar embed bench --n 20000` contra la base `radar` del laboratorio, con `RADAR_TEI_URL=http://localhost:8081`.

| Medida | Valor |
|---|---|
| Textos | 20.000, los primeros de `indexed_text` por `text_id` (orden por hash: casi todos de contratos, objeto y descripción) |
| Lote por petición | 256 (`--max-client-batch-size=256` en TEI) |
| Tokens según TEI | 1.651.023 (82,6 por texto) |
| Duración | 91,6 s |
| Ritmo | 218 textos/s (unos 18.000 tokens/s) |
| Memoria de GPU | 2.853 MiB antes, 3.672 MiB como máximo |
| Uso de GPU | 71,7 % de media en 108 muestras de un segundo; las muestras incluyen la lectura de los textos de la base antes de vectorizar |

A este ritmo, los 3,1 M de textos distintos de contratos ([T-009-api.md](T-009-api.md)) tardan unas 4 h de GPU.

## Q-10: ¿TEI da la salida de la ficha del modelo?

Sí. Con el ejemplo de la ficha del modelo (dos consultas con la instrucción `Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:` y dos documentos sin ella), `/v1/embeddings` de TEI devolvió vectores de 1.024 dimensiones con norma 1 y esta matriz de similitud coseno:

| | Documento 1 | Documento 2 |
|---|---|---|
| Consulta 1 | 0,7644 (ficha: 0,7646) | 0,1413 (ficha: 0,1414) |
| Consulta 2 | 0,1355 (ficha: 0,1355) | 0,6002 (ficha: 0,6000) |

La mayor diferencia es 0,0002.
