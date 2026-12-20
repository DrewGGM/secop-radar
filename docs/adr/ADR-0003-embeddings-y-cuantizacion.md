# ADR-0003: Qwen3-Embedding-0.6B con vectores binarios de 1.024 bits y reordenamiento en 256 dimensiones de media precisión

## Estado
Aceptada — 2026-11-19. La dimensión del vector de reordenamiento se confirma en T-012.

## Reversibilidad
- **Tipo de puerta:** de un solo sentido. Cambiar de modelo o de representación obliga a regenerar los vectores de todo el corpus y a repetir las mediciones publicadas.
- **Costo de revertir:** regenerar 5,7 M de embeddings (menos de 12 h en local según el escenario 2, o unos 17,8 USD por API en el peor caso, architecture.md §9) más repetir T-012, T-026 y T-027: unas 2 semanas.
- **Señal para revisarla:** SM-2 por debajo de 0,95 en T-012 (R-7), o similitud coseno media entre el modelo local y el alojado inferior a 0,99 en T-010 (A-3).

## Contexto
El corpus de contratos tiene 5,72 M de filas **[V]**. Con el vector completo en precisión simple serían 23,4 GB; el laboratorio es un portátil con 16 GB de memoria **[A]** (A-2). La instancia pública tiene 1 GB de base de datos. La consulta en línea necesita el mismo espacio vectorial que los documentos generados en local, porque los documentos se vectorizan en el laboratorio y las consultas en la nube.

## Factores de decisión
* **Imprescindible:** el mismo modelo con pesos abiertos (laboratorio) y alojado (consulta en línea).
* **Imprescindible:** índice de primera etapa ≤ 2 GB en memoria y recall@10 ≥ 0,95 respecto a la búsqueda exacta.
* **Imprescindible:** ≤ 640 bytes de vectores por texto (SM-2).
* **Deseable:** buen desempeño multilingüe y licencia permisiva.

## Decisión
1. **Modelo:** Qwen3-Embedding-0.6B, 1.024 dimensiones, licencia Apache-2.0. En el laboratorio se sirve con un contenedor de inferencia en GPU (Text Embeddings Inference, API compatible con `/v1/embeddings`) **[A]** (A-12); en línea, `@cf/qwen/qwen3-embedding-0.6b` en Workers AI. Las consultas llevan la instrucción de tarea que indica la ficha del modelo; los documentos no.
2. **Representación almacenada por texto:**
   - `emb_bin bit(1024)`: signo de cada componente del vector completo (`embed.Binarize`), con índice HNSW por distancia de Hamming.
   - `emb_half halfvec(256)`: las primeras 256 componentes renormalizadas a norma 1 (`embed.Truncate`), sin índice.
   - Total: 128 + 512 = 640 bytes. El vector completo no se guarda en la base.
3. **Búsqueda en dos etapas:** 400 candidatos por Hamming sobre `emb_bin`, reordenados por coseno sobre `emb_half`, se devuelven 100 a la fusión (architecture.md §8).
4. **Procesos abiertos y perfiles:** búsqueda exacta por coseno sobre `emb_half` de los procesos abiertos (miles), sin índice aproximado.
5. **Verdad de referencia para SM-2:** el subcomando `radar embed --dump-full <ruta>` escribe, solo en el laboratorio, los vectores completos en media precisión a un archivo local que no se versiona ni se publica; el arnés calcula con él los vecinos exactos, y el archivo se borra cuando ya no hace falta para medir.

## Consecuencias
### Positivas
- 3,7 GB en disco y 0,73 GB más el grafo HNSW en memoria para el corpus completo (architecture.md §6).
- Un solo modelo para laboratorio y nube: los documentos se vectorizan gratis en local.
### Negativas
- La binarización pierde información; la segunda etapa la recupera solo dentro de los 400 candidatos.
- La equivalencia entre el modelo local y el alojado es un supuesto (A-3) que hay que medir antes de construir sobre ella.
### Riesgos
- R-7: los textos cortos (objetos de pocas palabras) binarizados pueden colisionar y perder recall.
- La instrucción de consulta mal aplicada en uno de los dos lados desalinea los espacios; la prueba de T-010 la cubre.
### Puntos de sensibilidad
- Número de candidatos de la primera etapa (400) y `hnsw.ef_search`.
- La dimensión de reordenamiento (256) fija el presupuesto de SM-2.
### Puntos de compromiso
- Memoria y costo frente a recall. Se acepta perder hasta 5 puntos de recall@10 a cambio de usar menos de 1/6 de los bytes.

## Alternativas consideradas
1. **Vector completo en precisión simple con HNSW** — recall de referencia, pero 23,4 GB no caben en el laboratorio ni en la instancia pública.
2. **1.024 dimensiones en media precisión** — 11,7 GB; sigue sin caber en memoria.
3. **Solo 256 dimensiones en media precisión con HNSW** (512 bytes) — más simple, una etapa; queda como **alternativa A** si la binaria pierde recall.
4. **Cuantización por producto** — mejor compresión, pero pgvector no la ofrece y exigiría FAISS fuera de la base.
5. **Modelos más grandes de la misma familia (4B, 8B)** — mejor puntaje multilingüe según la ficha, pero generar 5,7 M de vectores en un portátil dejaría de caber en 12 h y el precio alojado es mayor.

### Alternativas definidas para R-7 (se prueban en este orden en T-012 si SM-2 < 0,95)
- **A.** Subir los candidatos de la primera etapa de 400 a 1.000. No cambia bytes; cuesta latencia.
- **B.** Primera etapa HNSW sobre `halfvec(256)` en lugar de bits (512 bytes, dentro del presupuesto).
- **C.** Reordenar con 512 dimensiones (128 + 1.024 = 1.152 bytes). **Excede el presupuesto de 640 bytes de SM-2**: si solo C alcanza 0,95, se publica que SM-2 no se cumplió con 640 bytes y se reporta el recall de cada opción; el objetivo no se reescribe.

## Notas de implementación
- `embed.Binarize(v []float32) []byte` y `embed.Truncate(v []float32, dims int) []float32` son funciones puras con pruebas de propiedad (longitud, norma 1, idempotencia de truncar dos veces).
- La columna `model` de `indexed_text` guarda el identificador del modelo; mezclar modelos en una búsqueda es un error que `search` rechaza.
- Prueba de aptitud: `uv run --project eval python -m radar_eval.recall --dataset recall --split dev --min 0.95`.
- Dependencia del arnés de evaluación: numpy 2.5.5 (BSD-3-Clause), para los vecinos exactos de `radar_eval.exact_knn` y el remuestreo de `radar_eval.recall`. Costo de salida bajo: solo esos dos módulos la usan.
