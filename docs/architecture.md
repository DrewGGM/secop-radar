# Arquitectura

Las marcas **[V]**, **[S]**, **[C]** y **[A]** se definen en [data-sources.md](data-sources.md). Precios y límites observados el 2026-11-19; cambian con frecuencia y se revisan al cerrar cada ciclo.

## 1. Preguntas de encuadre

| Pregunta | Respuesta |
|---|---|
| Dominio | Procesos y contratos públicos, quién compra, quién vende y quién representa a quién. Invariantes: un contrato pertenece a una entidad y a un proveedor; una persona natural nunca aparece identificada |
| Límites | Ingesta, recuperación, emparejamiento, grafo, consulta estructurada y agente son módulos de un solo servicio. La evaluación es un programa aparte que usa el servicio por su API |
| Datos | Una base relacional es la única fuente de verdad del servicio; los archivos crudos descargados son la fuente de verdad para reconstruirla |
| Carga | Escritura por lotes una vez al día; lectura esporádica (una demo de portafolio), con ráfagas cuando se comparte el enlace |
| Fallo | Si falla la fuente, se sirven los datos anteriores con su fecha. Si falla un modelo externo, la búsqueda léxica sigue |

## 2. Características de arquitectura

Siete como máximo, una rectora. La rectora rompe los empates: cuando una decisión mejora algo a costa de poder medir, gana poder medir.

| # | Característica | Por qué está | Función de aptitud |
|---|---|---|---|
| **1 (rectora)** | **Evaluabilidad** | El entregable es una tabla de resultados. Cada etapa de la recuperación tiene que poder encenderse y apagarse, y cada número tiene que poder regenerarse | `radar_eval.ci_gate`: corre todas las variantes sobre el conjunto de desarrollo contra una instantánea congelada y falla si alguna no produce resultados o si nDCG@10 cae más de 2 puntos respecto al archivo de referencia |
| 2 | Costo | Presupuesto cercano a cero; una demo que factura deja de existir | Prueba del tope de gasto (cierra por defecto); el informe de evaluación falla si el costo mediano por consulta supera SM-5; comprobación de tamaño de la base de la instancia pública ≤ 900 MB |
| 3 | Privacidad | El 84 % de los contratos son con personas naturales **[V]** | Prueba de esquema: ninguna columna de la lista prohibida; prueba de ingesta: `$select` ⊆ lista permitida; prueba de datos: ningún proveedor natural con nombre |
| 4 | Rendimiento | Una búsqueda que tarda no se usa; la investigación tiene que caber en la paciencia de una demo | El informe de evaluación registra p50 y p95 por variante y falla si la búsqueda supera 1,5 s o la investigación 30 s |
| 5 | Instalabilidad | Quien revisa ejecuta el código | Trabajo de CI que levanta `deploy/compose.yaml` en una máquina limpia y corre la prueba de humo |
| 6 | Seguridad | Entrada pública hacia un modelo de lenguaje y hacia una base de datos | Prueba de integración: el rol de solo lectura no puede escribir; pruebas de los casos de abuso; análisis de vulnerabilidades bloqueante |
| 7 | Modularidad | Una sola persona mantiene todo; los módulos deben poder cambiarse sin leer el resto | Prueba de reglas de importación entre paquetes (tabla del §5) |

### Árbol de utilidad

Cada hoja lleva (Importancia, Dificultad). Solo las (A, A) reciben diseño profundo.

```
Utilidad
├── Evaluabilidad
│   ├── Variantes conmutables por parámetro ─────────── (A, M)
│   └── Resultados reproducibles pese a datos que cambian a diario ── (A, A)
├── Costo
│   ├── Tope de gasto que cierra por defecto ────────── (A, M)
│   └── 5,7 M de textos indexados con los recursos de un portátil ── (A, A)
├── Privacidad
│   └── Ningún identificador personal en claro, tampoco en archivos crudos ── (A, A)
├── Rendimiento
│   ├── Búsqueda p95 ≤ 1,5 s sobre el corpus completo ─ (A, A)
│   └── Arranque en frío de la demo ─────────────────── (M, B)  aceptado
├── Instalabilidad
│   └── Un comando, sin credenciales ────────────────── (A, M)
├── Seguridad
│   ├── Consulta estructurada que no puede escribir ─── (A, M)
│   └── Texto de contratos tratado como dato hostil ─── (A, M)
└── Modularidad
    └── Cambiar de proveedor de modelos tocando un paquete ── (M, B)
```

### Escenarios de calidad para las hojas (A, A)

1. **Reproducibilidad.** *Fuente:* quien revisa el repositorio. *Estímulo:* ejecuta el comando de evaluación tres meses después de publicados los resultados. *Entorno:* laboratorio local, con los procesos abiertos de hoy distintos de los del día del etiquetado. *Artefacto:* arnés de evaluación y servicio. *Respuesta:* el arnés carga la instantánea congelada con la que se etiquetó y mide contra ella. *Medida:* las métricas de recuperación coinciden con las publicadas con diferencia absoluta ≤ 0,005.
2. **Escala con recursos de portátil.** *Fuente:* el autor. *Estímulo:* construye el índice de los textos únicos de 5,7 millones de contratos. *Entorno:* una máquina con 16 GB de memoria y una GPU de consumo **[A]** (A-2). *Artefacto:* canal de embeddings y base de datos local. *Respuesta:* el índice queda construido y consultable. *Medida:* menos de 12 horas de principio a fin, índice de primera etapa ≤ 2 GB en memoria, recall@10 ≥ 0,95 respecto a la búsqueda exacta.
3. **Identificadores personales.** *Fuente:* la actualización diaria. *Estímulo:* incorpora un contrato cuyo proveedor se identifica con cédula. *Entorno:* operación normal. *Artefacto:* ingesta, archivos crudos, base de datos, registros de ejecución. *Respuesta:* el número se transforma en memoria antes de cualquier escritura. *Medida:* cero apariciones del número en claro en la base, en los archivos crudos y en los registros, comprobado por una prueba con un documento centinela.
4. **Latencia de búsqueda.** *Fuente:* un visitante. *Estímulo:* busca contratos similares. *Entorno:* servicio activo, corpus completo en el laboratorio. *Artefacto:* módulo de búsqueda. *Respuesta:* devuelve diez resultados reordenados. *Medida:* p95 ≤ 1,5 s medido desde el cliente, con no más de 400 ms dentro de la base de datos.

## 3. Estilo

| Criterio | Este proyecto | Veredicto |
|---|---|---|
| Tamaño del equipo | Una persona | Un solo servicio desplegable |
| Independencia de despliegue | No se necesita | Despliegue acoplado |
| Consistencia | La ingesta escribe por lotes; todo lo demás lee | Una sola base relacional |
| Carga | Esporádica | Escalar a cero, sin componentes siempre encendidos |
| Madurez operativa | Sin guardias | Lo mínimo que haya que vigilar |

**Decisión: monolito modular.** Un binario con subcomandos (servir, ingerir, generar embeddings, construir el grafo, servidor de herramientas) sobre una base PostgreSQL. La evaluación es un segundo programa, en Python, que trata al servicio como caja negra. Detalle y alternativas en [ADR-0001](adr/ADR-0001-monolito-modular-en-go.md).

El sistema existe en dos despliegues del mismo código:

| | Laboratorio | Instancia pública |
|---|---|---|
| Dónde | Máquina del autor, contenedores | Alojamiento gratuito |
| Datos | Corpus completo de SECOP II | Porción: procesos abiertos y de los últimos 24 meses, contratos de personas jurídicas de los últimos 24 meses |
| Para qué | Medir | Mostrar |
| Personas naturales | Seudonimizadas | Además, excluidas de fichas, red y resultados con nombre |

## 4. Vista de contexto

```mermaid
C4Context
    title Contexto — secop-radar
    Person(pyme, "Encargado comercial de pyme", "Busca procesos que le sirven")
    Person(analista, "Periodista o analista", "Investiga proveedores y entidades")
    Person(dev, "Desarrollador", "Conecta su cliente de IA")
    System(radar, "secop-radar", "Búsqueda, emparejamiento e investigación sobre contratación pública")
    System_Ext(socrata, "datos.gov.co", "Datos abiertos de SECOP II, API SODA")
    System_Ext(modelos, "Proveedor de modelos", "Embeddings, reordenamiento y modelo de lenguaje")
    System_Ext(secop, "Portal SECOP II", "Registro oficial de cada proceso")

    Rel(pyme, radar, "Crea perfil, revisa coincidencias", "HTTPS")
    Rel(analista, radar, "Consulta redes, pregunta", "HTTPS")
    Rel(dev, radar, "Llama herramientas", "MCP sobre HTTPS")
    Rel(radar, socrata, "Descarga registros nuevos a diario", "HTTPS/JSON")
    Rel(radar, modelos, "Pide embeddings, reordenamiento y texto", "HTTPS/JSON")
    Rel(pyme, secop, "Abre el proceso oficial", "enlace")
```

## 5. Vista de contenedores y módulos

```mermaid
C4Container
    title Contenedores — secop-radar
    Person(usuario, "Usuario", "Pyme, analista o desarrollador")
    System_Ext(socrata, "datos.gov.co", "API SODA")
    System_Ext(modelos, "Proveedor de modelos", "Embeddings, reordenamiento, LLM")

    Container_Boundary(radar, "secop-radar") {
        Container(web, "Interfaz web", "React, TypeScript", "Búsqueda, perfil, fichas, traza; servida por el propio servicio")
        Container(api, "Servicio radar", "Go, un binario", "API REST, servidor MCP, búsqueda, emparejamiento, grafo, consulta estructurada, agente")
        Container(jobs, "Trabajos por lotes", "El mismo binario, subcomandos", "Ingesta, embeddings, grafo, alertas")
        ContainerDb(db, "Base de datos", "PostgreSQL + pgvector", "Tablas, texto, vectores, grafo, trazas, gasto")
        Container(eval, "Arnés de evaluación", "Python", "Conjuntos etiquetados, métricas, informes")
        ContainerDb(raw, "Archivos crudos", "NDJSON comprimido en disco", "Páginas descargadas ya transformadas; solo en el laboratorio")
    }

    Rel(usuario, web, "Usa", "HTTPS")
    Rel(usuario, api, "Llama herramientas", "MCP sobre HTTPS")
    Rel(web, api, "Consulta", "JSON/HTTPS")
    Rel(api, db, "Lee; escribe perfiles, trazas y gasto", "SQL")
    Rel(api, modelos, "Embedding de consulta, reordenamiento, LLM", "HTTPS")
    Rel(jobs, socrata, "Descarga páginas", "HTTPS")
    Rel(jobs, raw, "Escribe y relee", "archivo")
    Rel(jobs, db, "Carga por lotes", "SQL")
    Rel(jobs, modelos, "Embeddings de documentos", "HTTPS")
    Rel(eval, api, "Ejecuta variantes", "JSON/HTTP")
```

### Módulos, propiedad y contrato de integración

Todos viven en `internal/` y son paquetes Go. "Posee" significa que solo ese paquete escribe esas tablas.

| Paquete | Posee | Interfaz pública (en proceso) | Depende de | Patrón de integración |
|---|---|---|---|---|
| `platform` | Configuración, conexión a la base, registros, telemetría | `platform.Load`, `platform.OpenDB` | — | Núcleo compartido mínimo |
| `socrata` | — | `Client.Pages(ctx, Query)` | `platform` | Capa anticorrupción: los nombres de columna de la fuente no salen de `ingest` |
| `ingest` | `ingest_run`, archivos crudos | `Run(ctx, Options)`, `Allowlist(dataset)`, `Pseudonymize(...)` | `socrata`, `catalog` | Conformista hacia la fuente, traductor hacia `catalog` |
| `catalog` | `buyer`, `supplier`, `legal_rep`, `supplier_rep`, `tender`, `contract`, `bid` | Repositorios de lectura y `Upsert*` | `platform` | Servicio abierto para el resto |
| `embed` | — | `Embedder`, `Binarize`, `Truncate` | `platform` | Capa anticorrupción hacia el proveedor |
| `search` | `indexed_text`, `document_text` | `Service.Search(ctx, Request)`, `RRF`, `Reranker` | `catalog`, `embed` | Servicio abierto |
| `match` | `profile`, `alert` | `Service.CreateProfile`, `Matches`, `GenerateAlerts` | `search`, `catalog` | Cliente de `search` |
| `graph` | `edge`, `signal` | `Build`, `Neighbors`, `Signals` | `catalog` | Cliente de `catalog` |
| `llm` | — | `Client.Complete(ctx, Request)` | `platform` | Capa anticorrupción hacia el proveedor |
| `budget` | `daily_spend` | `Gate.Reserve(ctx, estimateUSD)` | `platform` | Núcleo compartido mínimo |
| `sqlqa` | Vistas `v_*`, `sql_query_log` | `Service.Answer`, `Guard.Check` | `llm`, `budget` | Cliente de las vistas, nunca de las tablas |
| `toolset` | — | `Tools()` con nombre, descripción, esquema y manejador de cada herramienta | `search`, `graph`, `sqlqa`, `catalog` | Lenguaje publicado: una sola definición para agente y MCP |
| `agent` | `investigation` | `Runner.Run(ctx, question, Limits)` | `llm`, `budget`, `toolset` | Orquestador |
| `mcpserver` | `api_key` | `New(...)` | `toolset`, `budget` | Servicio abierto hacia clientes externos |
| `httpapi` | `idempotency_key` | Manejadores HTTP | Todos los servicios | Adaptador de entrada |

Reglas de importación (función de aptitud de modularidad):

1. Ningún paquete de dominio importa `httpapi` ni `mcpserver`.
2. Solo `ingest` importa `socrata`.
3. Solo `embed` y `llm` hacen llamadas HTTP a proveedores de modelos.
4. `sqlqa` no importa `catalog`: solo conoce las vistas.
5. No existen paquetes `utils`, `common`, `helpers` ni `shared`.

Las funciones puras (fusión de listas, binarización, razones de coincidencia, clasificación de persona, validación del plan de consulta, métricas) no hacen entrada ni salida; la entrada y salida vive en los repositorios y adaptadores.

## 6. Datos

### Fuente de verdad

| Dato | Fuente de verdad | Reconstruible desde |
|---|---|---|
| Procesos, contratos, entidades, proveedores | Tablas de `catalog` | Archivos crudos, y estos desde la API |
| Texto indexado y vectores | `indexed_text` | `catalog` más el modelo de embeddings |
| Aristas y señales | `edge`, `signal` | `catalog` |
| Perfiles y alertas | `profile`, `alert` | No reconstruible; es el único dato propio de usuarios |
| Trazas y gasto | `investigation`, `sql_query_log`, `daily_spend` | No reconstruible; se purga a los 90 días |

### Modelo

```mermaid
erDiagram
    BUYER ||--o{ TENDER : publica
    BUYER ||--o{ CONTRACT : firma
    SUPPLIER ||--o{ CONTRACT : ejecuta
    SUPPLIER ||--o{ BID : presenta
    TENDER ||--o{ BID : recibe
    TENDER ||--o{ CONTRACT : origina
    SUPPLIER ||--o{ SUPPLIER_REP : tiene
    LEGAL_REP ||--o{ SUPPLIER_REP : representa
    INDEXED_TEXT ||--o{ DOCUMENT_TEXT : "compartido por"
    PROFILE ||--o{ ALERT : recibe
    TENDER ||--o{ ALERT : dispara

    BUYER {
        text buyer_id PK
        text nit
        text name
        text department
        text city
        text level
    }
    SUPPLIER {
        text supplier_id PK
        text kind "legal | natural"
        text doc_key "NIT en claro o HMAC"
        text name "nulo si natural"
        bool is_sme
        text department
    }
    LEGAL_REP {
        text rep_id PK "HMAC"
        text name
    }
    SUPPLIER_REP {
        text supplier_id FK
        text rep_id FK
        date first_seen
        date last_seen
        int contracts
    }
    TENDER {
        text tender_id PK
        text portfolio_id
        text buyer_id FK
        text title
        text description
        text method
        numeric base_price
        timestamptz published_at
        timestamptz bids_due_at
        text unspsc
        int unique_bidders
        bool awarded
        text url
        timestamptz source_updated_at
    }
    CONTRACT {
        text contract_id PK
        text portfolio_id
        text buyer_id FK
        text supplier_id FK
        text object
        text method
        numeric value
        date signed_at
        text unspsc
        text url
        timestamptz source_updated_at
    }
    BID {
        text tender_id FK
        text supplier_id FK
        date published_at
    }
    INDEXED_TEXT {
        bytea text_id PK "SHA-256 del texto normalizado"
        text body
        tsvector tsv
        bit emb_bin "1024 bits"
        halfvec emb_half "256 dimensiones"
        text model
    }
    DOCUMENT_TEXT {
        text doc_kind "tender | contract"
        text doc_id
        bytea text_id FK
    }
    PROFILE {
        uuid profile_id PK
        bytea token_hash
        text description
        text_array unspsc
        text_array departments
        numeric value_min
        numeric value_max
        halfvec emb
        timestamptz last_seen_at
    }
    ALERT {
        uuid profile_id FK
        text tender_id FK
        real score
        jsonb reasons
        timestamptz created_at
    }
```

Tablas fuera del diagrama por no tener relaciones de dominio: `edge(src_kind, src_id, dst_kind, dst_id, edge_type, weight, evidence)`, `signal(signal_type, subject_kind, subject_id, value, evidence, computed_at)`, `investigation`, `sql_query_log`, `daily_spend(day, cost_usd, requests)`, `ingest_run`, `idempotency_key`, `api_key`.

### Decisiones de datos

- **Texto único.** Muchos contratos comparten el mismo objeto palabra por palabra. El texto se normaliza (minúsculas, espacios, sin signos repetidos), se identifica por su SHA-256 y se indexa y vectoriza una vez; `document_text` lo enlaza con todos los documentos que lo usan. Cuántos textos únicos hay es una medición de T-011; hasta entonces el dimensionamiento usa el peor caso (un texto por documento).
- **Vectores en dos representaciones** ([ADR-0003](adr/ADR-0003-embeddings-y-cuantizacion.md)): 1.024 bits para la primera etapa con índice aproximado y 256 dimensiones de media precisión para reordenar. El vector completo de 1.024 dimensiones no se almacena.
- **Grafo en tablas** ([ADR-0006](adr/ADR-0006-grafo-estructurado-y-agente-propio.md)): aristas materializadas por lotes; vecindad con consultas recursivas acotadas a dos saltos.
- **Consistencia.** Fuerte dentro de la base. La ingesta trabaja por lotes en transacciones por página; las tablas derivadas (`indexed_text`, `edge`, `signal`, `alert`) se recalculan después de cada ingesta y pueden ir un lote por detrás: la respuesta siempre lleva la fecha del dato.
- **Migraciones.** SQL versionado, solo hacia adelante. Columnas nuevas, anulables o con valor por defecto; nunca se renombra en el sitio. Las tablas derivadas pueden borrarse y reconstruirse; `profile` y `alert` no.
- **Retención.** Trazas y registros de consultas: 90 días. Perfiles sin acceso en 180 días: se eliminan con sus alertas. Claves de idempotencia: 24 horas.

### Dimensionamiento [C]

| Representación | Bytes por texto | 5,72 M de textos (peor caso) |
|---|---|---|
| 1.024 dimensiones, precisión simple | 4.096 | 23,4 GB |
| 1.024 dimensiones, media precisión | 2.048 | 11,7 GB |
| 256 dimensiones, media precisión | 512 | 2,9 GB |
| 1.024 bits | 128 | 0,73 GB |
| **Elegida: 1.024 bits + 256 de media precisión** | **640** | **3,7 GB en disco; 0,73 GB más el grafo del índice en memoria** |

Instancia pública, estimación para 250.000 textos **[A]** (A-9): vectores 160 MB, texto e índice léxico 275 MB, tablas estructuradas 200 MB; unos 650 MB de 1 GB disponibles. La ventana de 24 meses es un parámetro: si la medición de T-015 supera 900 MB, se acorta.

### Idempotencia

"Exactamente una vez" se consigue con operaciones idempotentes, no con entrega garantizada.

| Operación | Llave | Almacén | Vigencia | Repetición | En curso |
|---|---|---|---|---|---|
| Página de ingesta | Llave natural del registro (`contract_id`, `tender_id`) más `row_hash` | La propia tabla (`INSERT ... ON CONFLICT DO UPDATE` solo si cambia el hash) | Permanente | Sin efecto | Un candado consultivo por conjunto impide dos ingestas simultáneas |
| Generación de alertas | `(profile_id, tender_id)` | Llave primaria de `alert` | Permanente | Sin efecto | Igual que la ingesta |
| `POST /v1/profiles` | Cabecera `Idempotency-Key` (UUID) | `idempotency_key`, escrita en la misma transacción que el perfil | 24 h | Misma llave y mismo cuerpo: se devuelve la respuesta original. Misma llave y otro cuerpo: 409 | 409 |
| `POST /v1/investigations` | Cabecera `Idempotency-Key` | `idempotency_key` más la fila de `investigation` | 24 h | Se devuelve la investigación existente, sin gastar de nuevo | 409 con el identificador de la investigación en curso |
| `POST /v1/sql-queries` | Cabecera `Idempotency-Key` | `idempotency_key` | 24 h | Respuesta original | 409 |
| `DELETE /v1/profiles/{id}` | El propio recurso | — | — | 404 la segunda vez | — |

## 7. API

REST con JSON, prefijo `/v1`, contrato primero en `api/openapi.yaml`. Paginación por cursor. Límite de tasa con cabeceras `X-RateLimit-*` y `Retry-After`.

| Método y ruta | Qué hace | Requisito |
|---|---|---|
| `GET /v1/tenders?q=&department=&method=&unspsc=&value_min=&value_max=&due_before=&variant=&cursor=` | Busca procesos abiertos | FR-6, FR-7, FR-8 |
| `GET /v1/contracts?q=&...&variant=&cursor=` | Busca contratos | FR-8 |
| `GET /v1/contracts/{id}/similar` | Contratos similares en otras entidades | FR-9 |
| `POST /v1/profiles` | Crea un perfil; devuelve `profile_id` y `token` una sola vez | FR-10 |
| `GET /v1/profiles/{id}/matches` | Coincidencias con razones (requiere el token) | FR-11 |
| `GET /v1/profiles/{id}/alerts.atom?token=` | Feed de alertas | FR-12 |
| `DELETE /v1/profiles/{id}` | Elimina perfil y alertas | FR-13 |
| `GET /v1/suppliers/{id}` | Ficha de proveedor persona jurídica | FR-14 |
| `GET /v1/suppliers/{id}/network?hops=` | Red hasta dos saltos | FR-15 |
| `GET /v1/buyers/{id}/signals` | Señales de una entidad | FR-16 |
| `POST /v1/sql-queries` | Pregunta en lenguaje natural sobre las vistas | FR-17, FR-18 |
| `POST /v1/investigations` y `GET /v1/investigations/{id}` | Lanza una investigación y consulta su estado, respuesta y traza | FR-19, FR-20 |
| `GET /v1/meta` | Fecha de última actualización por conjunto, estado del tope de gasto, variantes disponibles | FR-4, FR-5, FR-21 |
| `GET /healthz`, `GET /readyz`, `GET /metrics` | Operación | — |
| `POST /mcp` | Servidor de herramientas, transporte HTTP sin estado; requiere clave | FR-23 |

Toda respuesta con datos incluye el objeto `source`:

```json
{ "source": { "attribution": "Fuente: Portal de Datos Abiertos www.datos.gov.co", "license": "CC BY-SA 4.0", "updated_at": "2026-11-19T08:51:04Z" } }
```

Un solo sobre de error, nunca un 200 con error dentro:

```json
{ "error": { "code": "BUDGET_EXHAUSTED", "message": "El presupuesto diario de la demo se agotó; la búsqueda léxica sigue disponible.", "details": { "resets_at": "2026-11-20T00:00:00Z" } } }
```

Códigos estables: `INVALID_ARGUMENT` (400), `NOT_FOUND` (404), `IDEMPOTENCY_CONFLICT` (409), `QUERY_REJECTED` (422), `RATE_LIMITED` (429), `BUDGET_EXHAUSTED` (429), `UPSTREAM_UNAVAILABLE` (503), `INTERNAL` (500).

El parámetro `variant` acepta `fts`, `dense`, `hybrid`, `hybrid_rerank` (por defecto la mejor variante medida que quepa en el costo). `bm25` solo existe en el laboratorio.

## 8. Flujos

### Búsqueda combinada con reordenamiento

```mermaid
sequenceDiagram
    autonumber
    actor U as Usuario
    participant A as httpapi
    participant S as search
    participant E as embed
    participant D as PostgreSQL
    participant R as Reordenador

    U->>A: GET /v1/contracts?q=...&variant=hybrid_rerank
    A->>S: Search(Request)
    par Rama léxica
        S->>D: tsv @@ consulta, top 100
        D-->>S: lista léxica
    and Rama semántica
        S->>E: Embed(consulta)
        E-->>S: vector
        S->>D: vecinos por Hamming sobre emb_bin, top 400
        S->>D: reordenar por coseno sobre emb_half, top 100
        D-->>S: lista semántica
    end
    S->>S: fusión por rangos recíprocos, top 50
    S->>R: Rerank(consulta, 50 textos)
    alt Reordenador responde en 3 s
        R-->>S: puntajes
    else Tiempo agotado
        S->>S: conserva el orden de la fusión, marca degraded
    end
    S->>D: expandir textos a documentos y aplicar filtros
    S-->>A: resultados + variante + rangos por rama
    A-->>U: 200 con source
```

El emparejamiento de un perfil sigue el mismo camino con dos diferencias: la rama semántica es una búsqueda exacta sobre los procesos abiertos (son miles), y después del reordenamiento se calculan las razones con una función pura.

### Investigación

```mermaid
sequenceDiagram
    autonumber
    actor U as Usuario
    participant A as httpapi
    participant B as budget
    participant G as agent
    participant L as llm
    participant T as toolset
    participant D as PostgreSQL

    U->>A: POST /v1/investigations {question}
    A->>B: Reserve(estimación)
    alt Presupuesto agotado
        B-->>A: ErrExhausted
        A-->>U: 429 BUDGET_EXHAUSTED
    else Hay presupuesto
        A->>G: Run(question, Limits)
        loop Hasta 8 pasos o hasta la respuesta final
            G->>L: Complete(mensajes, herramientas)
            L-->>G: llamada a herramienta o respuesta
            G->>T: ejecutar herramienta (argumentos validados contra su esquema)
            T->>D: consulta de solo lectura
            D-->>T: filas
            T-->>G: resultado acotado, marcado como dato
            G->>D: guardar paso en investigation
        end
        G->>G: validar que cada cita existe en los resultados obtenidos
        G->>B: registrar costo real
        G-->>A: respuesta, citas, traza
        A-->>U: 201 con el identificador
    end
```

### Por qué esto es un agente y aquello no

El emparejamiento es un flujo determinista: siempre los mismos pasos en el mismo orden. La consulta estructurada también: generar, validar, ejecutar, y como mucho un reintento con el error. Solo la investigación usa un bucle en el que el modelo decide el siguiente paso, porque el número y el tipo de consultas dependen de lo que se va encontrando. Todo lo que rodea al modelo (límites, validación de argumentos, comprobación de citas, tope de gasto) es código.

## 9. Stack

Clasificación de subdominios: **núcleo** (recuperación y su medición, emparejamiento, señales, guarda de consultas) se construye; **de soporte** (ingesta, interfaz, alertas) se construye barato; **genérico** (inferencia de modelos, alojamiento, base de datos) se alquila o se adopta.

| Pieza | Elección | Por qué | Evidencia y salida |
|---|---|---|---|
| Servicio y trabajos por lotes | Go, un binario; biblioteca estándar para HTTP y registros | Es el lenguaje que el autor despliega más rápido; concurrencia y un solo artefacto para una ingesta de millones de filas | La versión estable se fija en `go.mod` en T-001 **[A]** (A-12) |
| Base de datos | PostgreSQL 17 con pgvector | Una sola pieza para tablas, texto, vectores y grafo; es la base que el autor ya opera | Imagen local `pgvector/pgvector:pg17`. Tipos de media precisión y de bits con índice aproximado según la documentación de pgvector **[A]** (A-12), se confirma en T-011 |
| Base de datos de la instancia pública | Neon, plan gratuito | 1 GB por proyecto, pgvector incluido, 100 horas de cómputo al mes, suspensión tras 5 minutos sin uso **[V]** [neon.com/pricing](https://neon.com/pricing) | Salida: cualquier PostgreSQL con pgvector; nada del diseño usa extensiones propias de Neon |
| Embeddings | Qwen3-Embedding-0.6B, 1.024 dimensiones | 64,33 en MTEB multilingüe según la ficha del propio modelo (junio de 2025), licencia Apache-2.0, dimensión ajustable **[V]** [ficha](https://huggingface.co/Qwen/Qwen3-Embedding-8B). Pesos abiertos para el laboratorio y la misma familia alojada para la consulta en línea | Alojado como `@cf/qwen/qwen3-embedding-0.6b` a 0,012 USD por millón de tokens **[V]** [Workers AI](https://developers.cloudflare.com/workers-ai/platform/pricing/). Equivalencia entre local y alojado **[A]** (A-3) |
| Reordenador | `@cf/baai/bge-reranker-base` | 0,003 USD por millón de tokens **[V]** misma página | Su calidad en español no está verificada; es una hipótesis de la ablación. Si no mejora, se desactiva |
| Modelo de lenguaje | Se elige entre tres candidatos por costo contra calidad en desarrollo | Gemini 3.1 Flash-Lite 0,25 / 1,50 USD por millón de tokens con capa gratuita de límites no verificados **[V]** [precios](https://aistudio.google.com/docs/pricing); `gpt-oss-120b` 0,35 / 0,75 y `qwen3-30b-a3b-fp8` 0,051 / 0,335 en Workers AI **[V]** | Detrás de `llm.Client`; cambiar de modelo es configuración |
| Inferencia gratuita | Workers AI, 10.000 neuronas diarias sin costo **[V]** | Embeddings de consulta y reordenamiento caben holgados | Uso por API REST desde fuera de Workers y aplicación de la cuota gratuita en ese caso **[A]** (A-12) |
| Servidor de herramientas | SDK oficial de MCP para Go | Go es SDK de nivel 1 y soporta la revisión 2026-07-28, que elimina el estado de sesión **[V]** [blog de MCP](https://blog.modelcontextprotocol.io/posts/2026-07-28/) | Versión y estabilidad del soporte **[A]** (A-12), se fija en T-038 |
| Alojamiento del servicio | Plataforma de contenedores que escale a cero (candidata: Cloud Run) | El binario es un contenedor; no hay nada siempre encendido | Capa gratuita no verificada **[A]** (A-4); se decide en T-008. Salida: cualquier plataforma que ejecute un contenedor |
| Interfaz | React con Vite y TypeScript, incrustada en el binario | Un solo desplegable; sin servidor de interfaz aparte | — |
| Evaluación | Python con uv, ruff y pytest; métricas escritas a mano | Es el lenguaje esperado para evaluación y permite cargar modelos locales para las comparaciones | — |
| Observabilidad | Registros JSON estructurados, métricas en formato Prometheus, trazas de modelo en tablas propias | Sin plataforma externa que mantener ni cuota que agotar | OpenTelemetry queda como punto de extensión, no como dependencia inicial |

### Modelo de costos [C]

Supuestos de tamaño: 100 tokens por texto de contrato **[A]**, 30 por consulta, 120 por candidato reordenado.

| Concepto | Cálculo | Costo |
|---|---|---|
| Embeddings del corpus completo por API (peor caso, sin deduplicar, 14,8 M de textos) | 1.480 M de tokens × 0,012 USD/M | 17,8 USD una vez; 0 si se generan en local |
| Embeddings de la porción pública (250.000 textos) | 25 M de tokens × 0,012 USD/M | 0,30 USD, o unos tres días de cuota gratuita |
| Embeddings diarios (unas 3.000 filas nuevas de procesos al día **[C]**) | 0,3 M de tokens | 0,004 USD |
| Una búsqueda con reordenamiento de 50 candidatos | 30 + 6.000 tokens | ≈ 0,00002 USD; unas 5.000 búsquedas diarias dentro de la cuota gratuita |
| Una consulta estructurada | 2.500 de entrada + 200 de salida | 0,0002 a 0,0010 USD según el modelo |
| Una investigación de 6 pasos | 18.000 de entrada + 1.800 de salida | 0,0015 USD (`qwen3-30b`), 0,0072 USD (Flash-Lite), 0,0077 USD (`gpt-oss-120b`) |

Tope diario por defecto: 0,30 USD (`RADAR_DAILY_BUDGET_USD`), es decir, unas 40 investigaciones con el modelo más caro de los tres. Además: la cuenta del proveedor de inferencia se mantiene sin medio de pago mientras sea posible, de modo que agotar la cuota gratuita produce errores y no cargos; y la plataforma de contenedores se limita a una instancia.

## 10. Diseño para el fallo

Todo punto de integración falla alguna vez. Qué pasa en cada uno:

| Integración | Tiempo máximo | Reintentos | Si sigue fallando |
|---|---|---|---|
| API de datos abiertos (lotes) | 60 s por página | 5, con espera exponencial y variación aleatoria ante 429 y 5xx | La ingesta se marca fallida y se reanuda desde la marca de agua; se sirven los datos anteriores |
| Embedding de consulta | 5 s | 1 | La búsqueda responde solo con la rama léxica y `degraded: true` |
| Reordenador | 3 s | 0 | Se conserva el orden de la fusión, `degraded: true` |
| Modelo de lenguaje | 30 s por llamada | 1 ante 5xx | Cortacircuitos: tras 5 fallos seguidos, 60 s sin llamar; la función responde `UPSTREAM_UNAVAILABLE` |
| Base de datos | 5 s por sentencia (3 s en consultas estructuradas); 10 conexiones | Espera de hasta 10 s en el arranque en frío | 503 |

- **Zona de sacrificio:** ante falta de presupuesto o de proveedor se pierden, en este orden, la investigación, la consulta estructurada, el reordenamiento y la rama semántica. La búsqueda léxica y las fichas no dependen de nada externo y se mantienen.
- **Resultados acotados:** toda consulta lleva límite; las consultas estructuradas, 200 filas; las herramientas del agente, 20 elementos y 4.000 caracteres por respuesta.
- **Estado estable:** purga diaria de trazas, claves de idempotencia y perfiles inactivos.
- **Gobernador:** la ingesta respeta un máximo de 4 peticiones simultáneas a la fuente.

## 11. Decisiones que atan el trabajo posterior

### AD-1 — Todo cambio de comportamiento de la recuperación es una variante con nombre
- **Ata a:** `search`, `match`, `httpapi`, arnés de evaluación.
- **Evita:** mejoras que no pueden compararse con lo anterior.
- **Regla:** ninguna etapa de recuperación se añade sin un valor de `Variant` que la active y una fila en la tabla de ablación.

### AD-2 — La evaluación mide por la API, contra una instantánea congelada
- **Ata a:** `radar_eval`, `httpapi`.
- **Evita:** medir un camino de código distinto del que se sirve, y números que cambian con los datos del día.
- **Regla:** el arnés no importa código del servicio ni consulta la base; el servicio acepta `RADAR_SNAPSHOT=<fecha>` para fijar "ahora".

### AD-3 — Los identificadores personales se transforman antes de la primera escritura
- **Ata a:** `ingest`, archivos crudos, registros.
- **Evita:** copias en claro en lugares que luego nadie revisa.
- **Regla:** la transformación ocurre en la función que recibe la página de la API; los archivos crudos guardan la página ya transformada.

### AD-4 — Los proveedores externos solo se llaman desde `embed` y `llm`, y toda llamada pasa por `budget`
- **Ata a:** `search`, `sqlqa`, `agent`, `mcpserver`.
- **Evita:** gasto sin contabilizar y dependencia de un proveedor repartida por el código.
- **Regla:** ningún otro paquete crea clientes HTTP hacia proveedores de modelos.

### AD-5 — Las herramientas se definen una vez
- **Ata a:** `toolset`, `agent`, `mcpserver`.
- **Evita:** que el agente y el servidor de herramientas diverjan.
- **Regla:** nombre, descripción, esquema y manejador de cada herramienta viven en `toolset`; todas son de solo lectura.

### AD-6 — La consulta estructurada solo ve vistas
- **Ata a:** `sqlqa`, migraciones.
- **Evita:** que un cambio de esquema rompa las consultas o exponga columnas.
- **Regla:** el rol `radar_ro` solo tiene `SELECT` sobre el esquema `qa`; añadir una columna a una vista es una migración revisada contra ADR-0004.

### AD-7 — Nombres del código en inglés, dominio documentado en español
- **Ata a:** todo el código y la API.
- **Evita:** dos vocabularios para lo mismo.
- **Regla:** se usan los nombres de la columna "Nombre en el código" del [glosario](prd.md#glosario).

## 12. Lo que deliberadamente no se construye todavía

| No se construye | Por qué | Qué lo forzaría |
|---|---|---|
| Base vectorial dedicada | pgvector alcanza para 5,7 M con vectores binarios | Que el escenario de calidad 4 no se cumpla en T-027 |
| Base de datos de grafos | Vecindad a dos saltos se resuelve con consultas recursivas | Preguntas a más de tres saltos en el conjunto de investigación |
| Cola o intermediario de mensajes | Un trabajo diario por lotes no lo necesita | Ingesta en tiempo casi real |
| Cuentas, contraseñas, proveedor de identidad | El perfil no guarda datos personales; un enlace secreto basta | Cobro o correo |
| Envío de correo | Requiere dominio, entregabilidad y un dato de contacto | Usuarios reales que lo pidan |
| Ajuste fino de embeddings | Primero hay que saber si el modelo base alcanza | Brecha persistente en el análisis de fallos del ciclo 2 |
| Extracción de entidades con modelo de lenguaje y resúmenes de comunidades precalculados | Las entidades ya vienen con llave; el costo de indexar con un modelo no compra nada medible aquí | Preguntas globales ("temas principales") en el conjunto de investigación |
| Marco de agentes, varios agentes | El bucle cabe en un archivo y se puede depurar | Nunca, salvo evidencia |
| Caché de respuestas | Sin tráfico que lo justifique | Mediciones de latencia o costo que lo pidan |
| Plataforma de observabilidad externa | Las trazas en tablas bastan para una persona | Más de un operador |
| Servicio en el borde delante del contenedor | El límite de tasa y el tope de gasto viven en el propio servicio | Abuso que el servicio no pueda absorber |
| Varios despliegues, réplicas, alta disponibilidad | Es una demo | — |

## 13. Diferido

- Modelo de lenguaje definitivo: lo decide la tabla de T-034 y T-037.
- Alojamiento del contenedor: lo decide T-008.
- Dimensión del vector de reordenamiento (256 o 512): lo decide T-012.
- Autenticación del servidor de herramientas más allá de claves estáticas (OAuth): espera a que exista un segundo cliente real.
