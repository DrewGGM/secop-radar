# Registro de decisiones de arquitectura

Solo las puertas de un solo sentido tienen ADR. Las decisiones reversibles se toman en la tarea que las necesita y quedan en [architecture.md](../architecture.md) o en el bloque de la tarea.

| ID | Título | Estado | Fecha | Tareas que la ejercen |
|---|---|---|---|---|
| [ADR-0001](ADR-0001-monolito-modular-en-go.md) | Monolito modular en Go con subcomandos | Aceptada | 2026-11-19 | T-001, T-003, T-007, T-038 |
| [ADR-0002](ADR-0002-postgresql-pgvector-como-unica-base.md) | PostgreSQL con pgvector como única base de datos | Aceptada | 2026-11-19 | T-002, T-005, T-011, T-015, T-026, T-027 |
| [ADR-0003](ADR-0003-embeddings-y-cuantizacion.md) | Qwen3-Embedding-0.6B, vectores binarios de 1.024 bits y reordenamiento en 256 dimensiones | Aceptada (dimensión a confirmar en T-012) | 2026-11-19 | T-010, T-011, T-012, T-027 |
| [ADR-0004](ADR-0004-privacidad-por-construccion.md) | Privacidad por construcción | Aceptada | 2026-11-19 | T-004, T-013, T-014, T-015, T-019, T-028, T-039 |
| [ADR-0005](ADR-0005-consulta-estructurada-sobre-vistas.md) | Consulta estructurada sobre vistas, con analizador, rol de solo lectura y límite de costo | Aceptada | 2026-11-19 | T-031, T-032, T-033, T-034 |
| [ADR-0006](ADR-0006-grafo-estructurado-y-agente-propio.md) | Grafo de llaves estructuradas en tablas y bucle de agente propio | Aceptada | 2026-11-19 | T-029, T-030, T-035, T-037 |
| [ADR-0007](ADR-0007-evaluacion-por-api-con-instantanea.md) | Evaluación por la API contra instantáneas congeladas y publicadas | Aceptada | 2026-11-19 | T-005, T-012, T-015, T-023, T-025, T-026, T-043 |

Plantilla para una nueva: copiar la estructura de ADR-0001 (Estado, Reversibilidad, Contexto, Factores de decisión, Decisión, Consecuencias, Alternativas consideradas, Notas de implementación). Una decisión que reemplaza a otra marca la anterior como "Reemplazada por ADR-NNNN".
