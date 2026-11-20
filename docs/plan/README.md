# Plan: hitos, dependencias y orden de recorte

El detalle de cada tarea está en [tasks.md](tasks.md). Cuatro ciclos de seis semanas a 8-10 h por semana (48-60 h por ciclo, 190-240 h en total). Tiempo fijo, alcance variable: si un ciclo no cabe, se recorta según el orden de la última sección; el ciclo no se alarga.

## Hitos

| Hito | Ciclo y semanas | Fechas | Tareas | Horas estimadas | Sale cuando |
|---|---|---|---|---|---|
| **M0 Esqueleto** | Ciclo 1, semanas 1-2 | 2026-11-23 → 2026-12-06 | T-001 a T-008 | 27 | Una búsqueda léxica de procesos abiertos viaja interfaz → API → base → interfaz en la URL pública, aparece en registros y métricas, la cubre la prueba de humo y la desplegó el pipeline; la actualización diaria programada corre |
| **M1 Riesgo principal: escala y cuantización** | Ciclo 1, semanas 3-4 | 2026-12-07 → 2026-12-20 | T-009 a T-012 | 17 | A-2, A-3, A-5, A-6 medidos; arnés de evaluación midiendo por la API; SM-2 sobre 100.000 textos publicado; dimensión de reordenamiento decidida |
| **M2 Fundacional: privacidad, ingesta y estado** | Ciclo 1, semanas 5-6 | 2026-12-21 → 2027-01-03 | T-013 a T-016 | 15 | Prueba centinela en verde; contratos completos en el laboratorio; porción pública medida ≤ 900 MB; FR-5 activo. **Ninguna tarea de M3 en adelante empieza antes** |
| **M3 Emparejamiento medido (US-1, US-2)** | Ciclo 2, semanas 1-5 | 2027-01-04 → 2027-02-07 | T-017 a T-026 | 46 (12 de etiquetado) | Tabla de `match` con línea base, ablación, costo y latencia publicada |
| **M4 Escala completa (US-4)** | Ciclo 2, semana 6 | 2027-02-08 → 2027-02-14 | T-027 | 4 + tiempo de máquina | SM-2 sobre el corpus completo y escenario de latencia 4 medidos |
| **M5 Grafo, señales y consulta estructurada (US-5, US-6)** | Ciclo 3 | 2027-02-15 → 2027-03-28 | T-028 a T-034, más T-039 adelantada | 44 (12 de etiquetado) | Red, señales y consulta estructurada por la API y en la interfaz; SM-3 publicado |
| **M6 Agente y servidor de herramientas (US-7, US-8)** | Ciclo 4, semanas 1-3 | 2027-03-29 → 2027-04-18 | T-035 a T-038 | 27 (12 de etiquetado) | SM-4 publicado; MCP en la instancia pública |
| **M7 Análisis y publicación** | Ciclo 4, semanas 4-6 | 2027-04-19 → 2027-05-09 | T-040 a T-043 | 16 | Análisis de fallos; interfaz de consulta e investigación; alertas; tabla final reproducida |

Total estimado: ~196 h. El ciclo 1 está en el límite (59 h): si M1 no cierra al final de la semana 4, la página de estado de T-016 pasa al ciclo 2 y el detector de FR-5 se queda en M2.

T-039 lleva número de M7 pero se ejecuta al final del ciclo 3, después de T-034, porque el ciclo 3 tiene holgura y US-5 es P0.

Puntos de control:
- Tras M0: US-1 funciona de punta a punta con búsqueda léxica.
- Tras T-022: US-1 y US-2 funcionan y se prueban por sí solas en la interfaz.
- Tras T-030: US-5 funciona por la API; tras T-039, en la interfaz.
- Tras T-032: US-6 funciona por la API.
- Tras T-035: US-7 funciona por la API.
- Tras T-038: US-8 funciona con un cliente MCP estándar.
- Tras T-043: US-9 se comprueba en una máquina limpia.

## Grafo de dependencias

```mermaid
flowchart LR
    T001[T-001] --> T002[T-002]
    T001 --> T003[T-003]
    T002 --> T004[T-004]
    T003 --> T004
    T004 --> T005[T-005] --> T006[T-006] --> T007[T-007] --> T008[T-008]
    T005 --> T009[T-009]
    T002 --> T010[T-010]
    T009 --> T011[T-011]
    T010 --> T011
    T011 --> T012[T-012]
    T004 --> T013[T-013]
    T013 --> T014[T-014]
    T011 --> T014
    T014 --> T015[T-015]
    T008 --> T015
    T004 --> T016[T-016]
    T008 --> T016
    T015 --> T017[T-017]
    T016 --> T017
    T012 --> T018[T-018]
    T017 --> T018
    T014 --> T019[T-019]
    T016 --> T019
    T017 --> T020[T-020]
    T020 --> T021[T-021]
    T018 --> T021
    T021 --> T022[T-022]
    T021 --> T023[T-023] --> T024[T-024] --> T025[T-025] --> T026[T-026] --> T027[T-027]
    T014 --> T028[T-028]
    T019 --> T028
    T028 --> T029[T-029] --> T030[T-030]
    T028 --> T031[T-031] --> T032[T-032] --> T033[T-033] --> T034[T-034]
    T017 --> T032
    T030 --> T035[T-035]
    T034 --> T035
    T035 --> T036[T-036] --> T037[T-037]
    T035 --> T038[T-038]
    T030 --> T039[T-039]
    T027 --> T039
    T037 --> T040[T-040]
    T035 --> T041[T-041]
    T021 --> T042[T-042]
    T040 --> T043[T-043]
    T041 --> T043
```

## Orden de recorte

Se recorta empezando por arriba. Lo que está en "Nunca" no se recorta: sin ello no hay tabla de resultados creíble, o la demo expone datos o factura.

| # | Se recorta | Qué se pierde | Qué queda |
|---|---|---|---|
| 1 | T-042 Alertas y feed (US-3, P1) | El hábito de volver | Coincidencias bajo demanda |
| 2 | T-038 Servidor MCP (US-8, P2) | Integración con clientes de IA | Las mismas herramientas dentro del agente |
| 3 | Filas G1a y G1b de la ablación del agente | Saber qué herramienta aporta | SM-4 con la variante completa |
| 4 | Fila A2 (BM25) | Comparación con BM25 | `fts` como línea léxica |
| 5 | La parte de investigación de T-041 (interfaz de la traza) | Ver la traza en pantalla | La traza por `GET /v1/investigations/{id}` |
| 6 | Reducir particiones de prueba a sus mínimos (30 en `match`, 60 en `sql`, 20 en `investigation`) | Intervalos más anchos | Las métricas con su protocolo intacto |
| 7 | El corpus completo de T-027 (se queda en 100.000 textos y se publica así) | SM-2 a escala de millones | SM-2 sobre 100.000 con la extrapolación marcada como **[C]** |
| Nunca | T-001 a T-026, T-028 a T-037, T-039, T-040, T-043; la parte de consulta estructurada de T-041 (US-6 es P0); T-027 con al menos los contratos similares (FR-9) | — | — |
