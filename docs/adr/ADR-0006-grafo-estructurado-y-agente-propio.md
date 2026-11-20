# ADR-0006: Grafo de llaves estructuradas en tablas y bucle de agente propio, sin marco ni varios agentes

## Estado
Aceptada — 2026-11-19

## Reversibilidad
- **Tipo de puerta:** de un solo sentido para el grafo (las señales, las fichas y el conjunto de investigación se definen sobre sus aristas); de dos sentidos para el bucle del agente, que cabe en un archivo.
- **Costo de revertir:** mover el grafo a una base de grafos, 2 semanas; cambiar el bucle por un marco, 3 a 5 días.
- **Señal para revisarla:** preguntas a más de tres saltos en el conjunto de investigación (architecture.md §12), o un p95 de `Neighbors` a dos saltos por encima de 400 ms.

## Contexto
Las entidades ya vienen con llave: código de proveedor, NIT, `rep_id`, identificador de proceso. Las preguntas del perfil de periodista (FR-15, FR-16, FR-19) son de vecindad corta: quién comparte representante, quién ofertó en los mismos procesos, qué entidad concentra contratos. Las técnicas tipo GraphRAG que extraen entidades con un modelo de lenguaje y precalculan resúmenes de comunidades sirven para preguntas globales sobre texto no estructurado, que aquí no hay. El presupuesto de gasto es 0,30 USD al día.

## Factores de decisión
* **Imprescindible:** cada arista y cada señal enlaza los registros que la producen (FR-15, FR-16, SM-C5).
* **Imprescindible:** costo de indexación cero en modelos de lenguaje.
* **Imprescindible:** límites del agente (pasos, costo, validación de argumentos y de citas) escritos en código, no en el prompt.
* **Deseable:** depurar una investigación leyendo una traza lineal.

## Decisión
**Grafo.** Tabla `edge(src_kind, src_id, dst_kind, dst_id, edge_type, weight, evidence)` materializada por `radar graph` después de cada ingesta, con tres tipos de arista:

| `edge_type` | De → a | Se deriva de | `evidence` |
|---|---|---|---|
| `represented_by` | proveedor → representante | `supplier_rep` | Hasta 20 `contract_id` |
| `bid_on` | proveedor → proceso | `bid` | `tender_id` |
| `co_bidder` | proveedor → proveedor | Dos ofertas en el mismo proceso | Hasta 20 `tender_id`; `weight` = número de procesos compartidos |

`Neighbors` usa una consulta recursiva acotada a `hops ≤ 2` y a 50 vecinos por salto, ordenados por peso. Las señales (FR-16) se calculan en SQL y se guardan en `signal` con su definición versionada (`signal_type` lleva sufijo `_v1`):
- `single_bidder_v1`: procesos de modalidad competitiva adjudicados con `proveedores_unicos_con = 1`, por entidad.
- `buyer_concentration_v1`: proporción del valor contratado por una entidad en sus últimos 24 meses que va a un solo proveedor persona jurídica; se muestra si supera 0,5 con al menos 5 contratos.
- `shared_rep_bidders_v1`: procesos con dos o más oferentes que comparten `rep_id`.

**Agente.** Un solo bucle en `internal/agent/runner.go`: el modelo recibe la pregunta y las seis herramientas de `toolset` (AD-5); en cada paso puede llamar herramientas o responder. Límites por defecto: 8 pasos, `RADAR_INVESTIGATION_MAX_USD` (0,02), 30 s por llamada al modelo, 120 s en total. La respuesta final es JSON con `claims[]` (texto y `citations[]` de identificadores) y `abstained`. `agent.ValidateCitations` exige que cada afirmación tenga al menos una cita y que cada cita aparezca en algún resultado de herramienta de la misma investigación; si falla, se pide una corrección una vez y, si vuelve a fallar, se devuelve la respuesta marcada como `unverified` y se cuenta como fallo en la evaluación. El modo `single_step` (línea base de SM-4) llama una vez a `search_contracts` con la pregunta y responde con ese resultado.

## Consecuencias
### Positivas
- Cero costo de indexación con modelos; el grafo se reconstruye desde `catalog` en minutos.
- Cada afirmación del agente es comprobable contra la traza (FR-20).
### Negativas
- Sin resolución difusa de nombres: el mismo proveedor con dos códigos queda como dos nodos. Se mide en una muestra y se reporta (PRD, decisiones de alcance).
- Las preguntas globales ("temas principales del año") no tienen buena respuesta.
### Riesgos
- Proveedores con miles de co-oferentes (grandes empresas de servicios) producen vecindades enormes; el límite de 50 por salto las recorta y la respuesta lo dice (`truncated`).
### Puntos de sensibilidad
- Umbrales de `buyer_concentration_v1`; cambiar uno es una señal nueva (`_v2`), no una edición.
### Puntos de compromiso
- Simplicidad y costo cero frente a cobertura de preguntas globales.

## Alternativas consideradas
1. **Base de grafos (Neo4j) o Apache AGE** — consultas de camino más expresivas; Neo4j es otra pieza que operar y AGE no está disponible en Neon **[A]**.
2. **GraphRAG con extracción de entidades por modelo de lenguaje y resúmenes de comunidades** — costo de indexación proporcional al corpus y entidades menos fiables que las llaves que ya existen.
3. **Marco de agentes** (por ejemplo los de Go como Eino o Genkit) — añade abstracciones sobre un bucle de 150 líneas y oculta la traza que FR-20 exige mostrar.
4. **Varios agentes (planificador, investigador, verificador)** — multiplica llamadas y costo; la verificación de citas es una función determinista, no un agente.

## Notas de implementación
- Prueba de aptitud: `go test -tags integration ./internal/graph/ -run TestNeighborsTwoHopsBounded` y `go test ./internal/agent/ -run 'TestLimits|TestValidateCitations'`.
