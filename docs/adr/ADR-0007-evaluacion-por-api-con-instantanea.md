# ADR-0007: Evaluación por la API contra instantáneas congeladas y publicadas

## Estado
Aceptada — 2026-11-19

## Reversibilidad
- **Tipo de puerta:** de un solo sentido. Las etiquetas se hacen contra los procesos abiertos y los datos de una fecha; sin la instantánea de esa fecha, las etiquetas pierden valor y las cifras publicadas no se pueden regenerar.
- **Costo de revertir:** volver a etiquetar (hasta 12 h por conjunto, PRD).
- **Señal para revisarla:** que la regeneración de una cifra publicada difiera en más de 0,005 (escenario de calidad 1).

## Contexto
La característica rectora es la evaluabilidad (architecture.md §2). Los procesos abiertos cambian a diario; un proceso etiquetado como relevante deja de estar abierto en semanas. AD-2 ya fija que el arnés mide por la API, no importando código del servicio. Falta decidir qué se congela, dónde vive y cómo se publica, con estas restricciones: el repositorio no puede alojar gigabytes, y los datos redistribuidos heredan CC BY-SA 4.0 y las salvaguardas de ADR-0004.

## Factores de decisión
* **Imprescindible:** que un tercero regenere cualquier cifra publicada con comandos del repositorio.
* **Imprescindible:** que la evaluación mida el mismo camino de código que se sirve.
* **Imprescindible:** que la partición de prueba no se use para ajustar (SM-C3).
* **Deseable:** que el CI ejecute una parte de la evaluación en minutos.

## Decisión
1. **Reloj fijo.** El servicio acepta `RADAR_SNAPSHOT=<RFC 3339>`; `platform.Clock.Now()` devuelve esa fecha en toda definición de "ahora" (proceso abierto, ventanas de 24 meses, señales). Con `RADAR_SNAPSHOT` definido, los subcomandos `ingest`, `graph` y `alerts` se niegan a correr.
2. **Instantánea por alcance.** `radar snapshot create --at <fecha> --scope <alcance> --out <archivo>` produce un volcado `pg_dump -Fc` del alcance necesario, con `legal_rep.name` sustituido por su token (ADR-0004). La única excepción es `--for-demo`, que conserva los nombres para cargar la instancia pública, escribe fuera de `eval/` y nunca se publica. El código vive en un paquete nuevo, `internal/snapshot`, que depende de `platform` y de ningún paquete de dominio:

   | Alcance | Contenido | Conjuntos | Tamaño esperado |
   |---|---|---|---|
   | `open-tenders` | Procesos abiertos en la fecha y sus textos y vectores | `match` | Decenas de MB **[A]** |
   | `recall-100k` | 100.000 textos de contratos con vectores y la lista de consultas | `recall` (ciclo 1) | ≈ 120 MB **[C]** |
   | `public-slice` | La porción de la instancia pública en la fecha, con grafo y señales | `sql`, `investigation` | ≤ 900 MB (T-015) |

   El corpus completo de SM-2 no se publica como volcado: se documenta cómo reconstruirlo desde la API y los archivos crudos con `radar ingest` y `radar embed` (unas 20 h de máquina).
3. **Publicación.** Cada volcado se sube como recurso de un lanzamiento del repositorio y se registra en `eval/snapshots.lock` (identificador, alcance, fecha, SHA-256, URL, licencia CC BY-SA 4.0). `radar snapshot restore --id <id>` lo descarga, verifica el hash y lo restaura en la base de compose.
4. **Medición.** El arnés (`eval/radar_eval`) solo llama a la API HTTP del servicio levantado con `RADAR_SNAPSHOT`. No importa código Go ni abre conexiones a la base. La única excepción es la verdad de referencia de SM-2, que se calcula sobre el archivo de vectores completos (ADR-0003, punto 5).
5. **Particiones y conteo.** Cada conjunto declara su instantánea en `eval/datasets/<conjunto>/dataset.json` junto con las particiones. `radar_eval.run --split test` registra cada ejecución en `eval/results/runs.jsonl` (commit, conjunto, variantes, fecha) y se niega a ejecutar una cuarta vez sobre la partición de prueba del mismo conjunto.
6. **CI.** El trabajo `eval-gate` restaura la instantánea `open-tenders` y ejecuta `radar_eval.ci_gate` sobre la partición de desarrollo con las variantes que no dependen de proveedores (`baseline`, `fts`). Las variantes con modelos se comprueban en local en el nivel L4 antes de cerrar cada hito.

## Consecuencias
### Positivas
- Las cifras se regeneran con dos comandos (restaurar, ejecutar) sin acceso a la API de la fuente.
- El servicio medido es el servicio que se despliega.
### Negativas
- Tres alcances de instantánea que mantener y publicar.
- El recall sobre el corpus completo solo lo puede reproducir quien reconstruya el corpus.
### Riesgos
- Los recursos de un lanzamiento tienen un tamaño máximo por archivo (2 GiB **[S]**); `public-slice` debe quedar por debajo. Q-8.
### Puntos de sensibilidad
- `platform.Clock`: cualquier `time.Now()` directo en código de dominio rompe la reproducibilidad. Lo detecta la prueba `internal/archtest`.
### Puntos de compromiso
- Reproducibilidad estricta frente a medir sobre datos de hoy.

## Alternativas consideradas
1. **Evaluar con código importado del servicio** — más rápido, pero mide un camino que no se sirve (contra AD-2).
2. **Congelar solo los identificadores y volver a descargarlos** — la fuente actualiza registros en el sitio; los valores cambiarían.
3. **Versionar los datos en el repositorio con Git LFS** — la cuota gratuita de LFS es pequeña y los clones se vuelven pesados.

## Notas de implementación
- Prueba de aptitud rectora: `uv run --project eval python -m radar_eval.ci_gate --reference eval/results/reference-dev.json --max-drop 0.02`.
- `internal/archtest` prohíbe `time.Now` fuera de `internal/platform` y de las pruebas.
