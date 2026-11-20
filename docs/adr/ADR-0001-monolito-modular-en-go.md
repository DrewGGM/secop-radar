# ADR-0001: Monolito modular en Go con subcomandos

## Estado
Aceptada — 2026-11-19

## Reversibilidad
- **Tipo de puerta:** de un solo sentido. El lenguaje del servicio condiciona todos los paquetes, las pruebas y el contenedor.
- **Costo de revertir:** reescribir el servicio completo; entre 4 y 6 semanas del presupuesto (un ciclo entero).
- **Señal para revisarla:** que una pieza necesaria no tenga biblioteca utilizable en Go (por ejemplo, el analizador de SQL de ADR-0005 o el SDK de MCP) y la alternativa exija más de una semana de trabajo propio.

## Contexto
Una persona, 8-10 horas por semana, presupuesto cercano a cero. El sistema tiene ingesta por lotes de millones de filas, un servicio HTTP con búsqueda y un agente, y un servidor MCP. La demo debe escalar a cero, así que el arranque en frío y la memoria del contenedor cuentan. La evaluación se hace en Python, como programa aparte (ADR-0007).

## Factores de decisión
* **Imprescindible:** un único artefacto desplegable que sirva la API, la interfaz y los trabajos por lotes.
* **Imprescindible:** arranque en frío corto y poca memoria en una plataforma que escala a cero.
* **Imprescindible:** que el autor lo pueda desplegar y depurar sin aprender un lenguaje nuevo.
* **Deseable:** concurrencia simple para la ingesta (4 peticiones simultáneas, ver architecture.md §10).
* **Deseable:** SDK oficial de MCP disponible.

## Decisión
Un binario Go (`cmd/radar`) con subcomandos `serve`, `migrate`, `ingest`, `embed`, `graph`, `alerts`, `purge`, `snapshot` y `mcp`. Los módulos son paquetes bajo `internal/` con las reglas de importación de architecture.md §5. La interfaz React se compila aparte y se incrusta en el binario con `embed.FS`. La evaluación es un proyecto Python independiente en `eval/` que solo habla con el servicio por HTTP.

## Consecuencias
### Positivas
- Un solo contenedor y un solo pipeline; el walking skeleton toca todo con poco cableado.
- Las fronteras entre módulos son llamadas en proceso: sin red, sin serialización, sin versionado entre servicios.
- El arranque de un binario estático es del orden de decenas de milisegundos **[A]**; el arranque en frío lo domina la base de datos.
### Negativas
- Los modelos de embeddings no corren dentro de Go: en el laboratorio se sirven con un contenedor de inferencia aparte y se llaman por HTTP (ADR-0003).
- El analizador de SQL elegido en ADR-0005 usa cgo, lo que obliga a una imagen base con glibc.
### Riesgos
- La disciplina modular depende de una prueba de reglas de importación; sin ella el monolito se enreda.
### Puntos de sensibilidad
- Las reglas de importación de architecture.md §5 y la prueba `internal/archtest`.
- AD-4: solo `embed` y `llm` llaman a proveedores de modelos.
### Puntos de compromiso
- Velocidad de entrega y operación mínima frente a la posibilidad de escalar o desplegar módulos por separado, que este proyecto no necesita.

## Alternativas consideradas
1. **Java con Spring Boot** — el autor lo domina, pero la JVM arranca más lento y usa más memoria en una plataforma que escala a cero; una imagen nativa con GraalVM añade tiempo de compilación y restricciones de reflexión que no compran nada medible aquí.
2. **Python con FastAPI** — comparte lenguaje con la evaluación, pero mezclaría el código medido con el que mide (contra AD-2) y la ingesta de millones de filas es más lenta sin trabajo extra.
3. **TypeScript en Cloudflare Workers** — escala a cero sin costo, pero la ingesta de horas y las consultas largas no caben en los límites de ejecución de una función, y partiría el sistema en dos lenguajes de servidor.
4. **Servicios separados (ingesta, búsqueda, agente)** — independencia de despliegue que una persona no necesita, a cambio de red, contratos y tres despliegues.

## Notas de implementación
- `go.mod` fija la versión de Go y de cada dependencia en T-001 (A-12).
- Prueba de aptitud: `go test ./internal/archtest/...` falla ante cualquier importación prohibida o paquete llamado `utils`, `common`, `helpers` o `shared`.
- Toda dependencia nueva se añade con una línea en este ADR o en el que la motive: nombre, licencia, último lanzamiento y costo de salida.

| Dependencia | Para qué | Licencia | Costo de salida |
|---|---|---|---|
| `github.com/jackc/pgx/v5` | Controlador y grupo de conexiones de PostgreSQL | MIT | Medio: todos los repositorios la usan |
| `github.com/pressly/goose/v3` | Migraciones SQL embebidas, solo hacia adelante | MIT | Bajo: los archivos son SQL plano |
| `github.com/prometheus/client_golang` | Métricas `/metrics` | Apache-2.0 | Bajo |
| `github.com/google/uuid` | Identificadores de perfil e investigación | BSD-3-Clause | Bajo |
