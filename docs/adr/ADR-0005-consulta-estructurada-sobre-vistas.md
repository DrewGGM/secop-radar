# ADR-0005: Consulta estructurada verificable sobre vistas, con analizador de SQL, rol de solo lectura y límite de costo

## Estado
Aceptada — 2026-11-19

## Reversibilidad
- **Tipo de puerta:** de un solo sentido. Las preguntas del conjunto etiquetado, sus consultas de referencia y las métricas de SM-3 se escriben contra estas vistas; cambiar su forma invalida el conjunto.
- **Costo de revertir:** reescribir las consultas de referencia (unas 120) y repetir T-034: una semana.
- **Señal para revisarla:** exactitud de ejecución por debajo del 60 % con los tres modelos candidatos (A-13), con fallos atribuibles a la forma de las vistas y no al modelo.

## Contexto
FR-17 pide responder en lenguaje natural mostrando la consulta, el resultado, el número de filas y la fecha de los datos. FR-18 pide rechazar sin ejecutar lo que modifica datos, sale de las tablas permitidas o es demasiado caro. La entrada es pública y la genera un modelo de lenguaje: hay que suponer que la consulta generada es hostil.

## Factores de decisión
* **Imprescindible:** que ninguna consulta pueda escribir, aunque el modelo y la validación fallen a la vez.
* **Imprescindible:** que el modelo solo vea columnas revisadas contra ADR-0004.
* **Imprescindible:** rechazo antes de ejecutar para consultas caras.
* **Deseable:** que el esquema que ve el modelo sea estable aunque cambien las tablas internas.

## Decisión
Defensa en cuatro capas; cualquiera de ellas basta para bloquear una escritura:

1. **Superficie:** esquema `qa` con vistas `v_*` (`qa.v_contract`, `qa.v_tender`, `qa.v_buyer`, `qa.v_supplier`, `qa.v_bid`, `qa.v_supplier_rep`), con comentarios de columna en español que se pasan al modelo. `qa.v_supplier_rep` expone `rep_key` (16 hex del `rep_id`) y nunca el nombre. Añadir una columna es una migración revisada contra ADR-0004 (AD-6).
2. **Analizador (`sqlqa.Guard.Check`):** se analiza la consulta con el analizador real de PostgreSQL (`github.com/pganalyze/pg_query_go`, que envuelve `libpg_query`). Se acepta solo si: es exactamente una sentencia `SELECT` (se admiten `WITH` de solo lectura); toda relación referida está en el esquema `qa`; toda función está en una lista permitida (agregados, fecha y hora, texto, matemáticas); no aparecen `FOR UPDATE`, `INTO`, `pg_*`, `set_config`, `dblink`, `lo_*` ni llamadas a procedimientos. La consulta aceptada se envuelve en `SELECT * FROM (<consulta>) AS q LIMIT 201`.
3. **Costo:** `EXPLAIN (FORMAT JSON)` y rechazo si el costo total estimado supera `RADAR_SQL_MAX_COST` (valor inicial 5.000.000, se calibra en T-031 con las consultas de referencia).
4. **Ejecución:** conexión con el rol `radar_ro` (solo `USAGE` y `SELECT` sobre `qa`, sin acceso a `public`), dentro de `BEGIN READ ONLY` con `SET LOCAL statement_timeout = '3s'`. Se devuelven 200 filas y `truncated: true` si hubo 201.

Flujo determinista, no agente: generar, validar, ejecutar, y como mucho un reintento con el mensaje de error del analizador o de la base (architecture.md §8). Cada respuesta incluye la consulta ejecutada, columnas, filas, número de filas, `truncated` y la fecha de los datos.

## Consecuencias
### Positivas
- Verificable: quien lee ve la consulta y puede ejecutarla.
- La seguridad no depende de que el modelo obedezca; depende del rol de la base.
### Negativas
- `pg_query_go` usa cgo: compilación con `CGO_ENABLED=1` e imagen final con glibc (ADR-0001).
- La lista permitida de funciones rechaza consultas legítimas que usen funciones raras; se amplía con evidencia del conjunto de desarrollo.
### Riesgos
- Una vista que une tablas grandes sin índice hace que muchas consultas superen el límite de costo. Se mide en T-031.
### Puntos de sensibilidad
- `RADAR_SQL_MAX_COST`, `statement_timeout`, el límite de 200 filas.
### Puntos de compromiso
- Expresividad de las preguntas frente a superficie de ataque y estabilidad del conjunto etiquetado.

## Alternativas consideradas
1. **Plantillas de consulta con parámetros** que el modelo elige y rellena — más seguro, pero no es texto a SQL y no mide lo que SM-3 quiere medir.
2. **Acceso del modelo a las tablas internas** — más expresivo, pero expone columnas que ADR-0004 no revisó y ata el conjunto a migraciones internas.
3. **Validación con expresiones regulares** — fácil de evadir con comentarios, comillas y CTE; no se acepta como capa de seguridad.
4. **Analizador en Go puro** derivado de otro dialecto — sin cgo, pero no reconoce toda la gramática de PostgreSQL y podría aceptar lo que la base interpreta distinto.

## Notas de implementación
- Prueba de aptitud: `go test -tags integration ./internal/sqlqa/ -run TestReadOnlyRole` intenta `INSERT`, `UPDATE`, `DELETE`, `CREATE`, `COPY` y `SELECT` sobre `public.*` con el rol `radar_ro` y espera error de permisos en todos.
- `go test ./internal/sqlqa/ -run TestGuard` recorre la tabla de casos de rechazo de [security-baseline.md](../security-baseline.md) (AB-7 a AB-9).

| Dependencia | Para qué | Licencia | Costo de salida |
|---|---|---|---|
| `github.com/pganalyze/pg_query_go` | Analizar SQL con la gramática de PostgreSQL | BSD-3-Clause | Medio: solo lo usa `sqlqa.Guard` |
