# T-008 · Alojamiento de la instancia pública

Fecha de la consulta: 2026-11-21 (UTC). Resuelve A-4 ([prd.md](../prd.md)) y Q-2 ([open-questions.md](../open-questions.md)).

A-4 dice: «La capa gratuita del alojamiento de contenedores elegido admite un servicio que escala a cero sin costo». Queda refutada si «la página de precios lo contradice o exige pago mínimo».

## Resultado

A-4: verdadero (Cloud Run con facturación por petición y sin instancias mínimas; fuentes y condiciones abajo).

Plataforma elegida: **Cloud Run**, región `us-east1` (Carolina del Sur), facturación por petición, `--min-instances 0` y `--max-instances 1`. La base es Neon en `aws-us-east-1`, para que el servicio y la base queden en la misma costa. La actualización diaria corre en un flujo programado de GitHub Actions (`ingest-demo.yml`, TD-8).

## Cloud Run

Páginas consultadas el 2026-11-21:

- Precios: <https://cloud.google.com/run/pricing> (la página no muestra fecha de actualización).
- Capa gratuita de Google Cloud: <https://cloud.google.com/free/docs/free-cloud-features> («Last updated 2026-11-13 UTC»).
- Instancias mínimas: <https://cloud.google.com/run/docs/configuring/min-instances> («Last updated 2026-11-18 UTC»).
- Instancias máximas: <https://cloud.google.com/run/docs/configuring/max-instances> («Last updated 2026-11-18 UTC»).
- Artifact Registry: <https://cloud.google.com/artifact-registry/pricing>.

Lo que dicen, citado de cada página:

| Punto | Texto de la página | Página |
|---|---|---|
| Capa gratuita con facturación por petición | «CPU - First 180,000 vCPU-seconds free per month RAM - First 360,000 GiB-seconds free per month Requests - 2 million requests free per month» | Precios |
| Escalar a cero no cuesta | «Idle instances that are not minimum instances are not charged.» | Precios |
| Qué se factura por petición | «By default, Cloud Run only charges for the CPU and memory allocated to an instance when: The instance is starting. The instance is gracefully shutting down (handling the SIGTERM signal). At least one request is being processed by the instance.» | Precios |
| Sin pago mínimo | «you are billed only for usage past the free tier» | Precios |
| Ámbito de la capa | «The free tier usage is aggregated across projects by billing account and resets every month» | Precios |
| Hace falta cuenta de facturación | «To use products that have a Free Tier, you need a Google Cloud billing account.» | Capa gratuita |
| La capa puede cambiar | «The Free Tier has no end date, but Google reserves the right to change the offering, including changing or eliminating usage limits, with 30 days' advance notice.» | Capa gratuita |
| Escalado por defecto | «For Cloud Run services, Cloud Run, by default, scales in to the number of instances based on the number of incoming requests.» | Instancias mínimas |
| El máximo no es absoluto | «this maximum setting can be exceeded for a brief period due to circumstances such as traffic spikes» | Instancias máximas |
| Salida a internet | «Outbound internet data transfer […] with a free tier of 1GiB free data transfer within North America per month» | Precios |
| Registro de imágenes | «Artifact Registry 0.5 GB of storage per month.» | Capa gratuita |
| Secretos | «Secret Manager 6 active secret versions per month. 10,000 access operations per month.» | Capa gratuita |
| Registros | «First 50 GiB of log data per project per month.» | Capa gratuita |

Por qué A-4 es verdadero: ninguna de las páginas pide un pago mínimo, y una instancia que no es mínima y está inactiva no se cobra. Las condiciones que no cambian el veredicto pero sí la operación:

- La cuenta de facturación necesita un medio de pago; lo que pase de la capa gratuita se cobra a tarifa normal. Por eso: `--max-instances 1`, alerta de presupuesto en la cuenta de facturación y revisión mensual (R-5).
- El máximo de instancias puede superarse un rato en un pico, así que el tope de una instancia no es un tope de gasto. El tope de gasto real es la alerta de presupuesto.
- La capa puede cambiar con 30 días de aviso (R-5).
- Con facturación por instancia (`--no-cpu-throttling`) la capa es otra (240.000 vCPU-segundos) y se cobra la vida entera de la instancia. `deploy.yml` fija `--cpu-throttling`, que es la facturación por petición.

### Consumo esperado [C]

Es una estimación, no una medición. Supone 1 vCPU y 512 MiB por instancia.

| Uso | Supuesto | vCPU-segundos al mes |
|---|---|---|
| Sonda (`probe.yml`) | 120 ejecuciones al mes; cada una con arranque en frío, unos 10 s facturados | 1.200 |
| Prueba de humo tras despliegue | 30 despliegues al mes, 10 s cada uno | 300 |
| Visitas | 5.000 búsquedas al mes, 0,5 s cada una | 2.500 |
| Total | | ≈ 4.000 de 180.000 (2 %) |

La memoria va en la misma proporción: unos 2.000 de 360.000 GiB-segundos. La ingesta diaria no corre en Cloud Run sino en el ejecutor de GitHub, así que no consume capa.

Imagen: la del servicio pesa 35.040.586 bytes comprimida (`docker save secop-radar-app | gzip -c | wc -c`, medido el 2026-11-21 sobre el commit effe923 más este cambio, que no toca la imagen). Caben unas 14 en los 0,5 GB gratuitos de Artifact Registry. El repositorio debe llevar una política de limpieza que guarde las 3 más recientes: la desplegada, la anterior (la que usa la reversión) y una de margen. Está pendiente con el resto del proyecto de Google Cloud (ver al final).

## Alternativa: Fly.io

Página consultada el 2026-11-21: <https://fly.io/pricing/> (versión en Markdown: <https://fly.io/pricing.md>, sin fecha de actualización).

| Punto | Texto de la página |
|---|---|
| Plan gratuito | «Free, with $5 of usage every month» |
| Medio de pago | «Credit card required.» |
| Crédito inicial | «Start on the Free plan with $1 of starter credit, no credit card required.» |
| Máquina parada | «Stopped Machine, per GB rootfs — $0.15» (por mes) |
| Máquina más pequeña | «shared-cpu-1x · 256MB $0.0030» por hora, «$2.19» por mes |

En Fly.io se puede escalar a cero sin pago mínimo, pero no sin costo. Una máquina parada sigue cobrando su disco raíz, y todo sale de un crédito de 5 USD al mes, no de una capa de uso gratuito. No se elige: con Cloud Run el mismo uso queda dentro de la capa, y el crédito de Fly.io es más fácil de agotar.

## Ensayo local del despliegue

Se hizo el 2026-11-21 con la imagen de `deploy/Dockerfile` (`docker compose -f deploy/compose.yaml build app`). Corrieron, contra una base de prueba `radar_t008` en el PostgreSQL de compose, los mismos comandos de contenedor que usan `deploy.yml` e `ingest-demo.yml`:

| Paso | Resultado |
|---|---|
| `radar migrate` con `RADAR_DEPLOYMENT=demo` | 2 migraciones aplicadas |
| `radar ingest --dataset tenders --since 2026-11-18` | Falló: `tls: failed to verify certificate: x509: certificate signed by unknown authority`. La imagen final (`debian:trixie-slim`) no trae certificados de CA |
| La misma ingesta con el paquete de CA montado en `/etc/ssl/certs/ca-certificates.crt` | 6.615 filas en 9,6 s |
| `radar index` | 6.615 documentos enlazados |
| `radar serve` sin `RADAR_SNAPSHOT` (reloj real) | `scripts/smoke.sh` ok (20 resultados con `source`) |
| `scripts/probe.sh` | ok. `request_id 3a3e0aa7-fa00-48d8-a62c-972aaa6ea977` aparece en la línea `"msg":"request"` del registro del contenedor |

Lo que dejó el ensayo:

- **Certificados de CA.** `ingest-demo.yml` le presta a la ingesta el paquete del ejecutor con un montaje de solo lectura. El servicio desplegado no hace hoy llamadas HTTPS salientes. La conexión a Neon con `sslmode=require&channel_binding=require` cifra el canal y autentica al servidor con el enlace de canal SCRAM, sin verificar la CA. En cambio `sslmode=verify-full` y los clientes de modelos (T-010, T-032) necesitan que la imagen traiga `ca-certificates`. Esto es un cambio de `deploy/Dockerfile`, que esta tarea no puede tocar.
- **Frescura.** `source.updated_at` de la búsqueda es la fecha de última publicación más reciente de la fuente, no la hora de la actualización. El mismo día, `rowsUpdatedAt` del conjunto `p6dx-8zbt` era 2026-11-21T09:11:09Z y el máximo de `fecha_de_ultima_publicaci` era 2026-11-19T07:28:56 (hora de Bogotá, 12:28:56Z), unas 45 h antes. Con esa fecha, una sonda de menos de 36 h fallaría aunque la actualización diaria funcionara. Por eso `probe.sh` mide la frescura con el `updated_at` de `/v1/meta`, que según T-016 es la fecha de la última ejecución exitosa. Mientras `/v1/meta` no exista, la sonda muestra la marca de la fuente sin juzgarla, y la alerta de una actualización fallida es `ingest-demo.yml` en rojo.
- Los registros son JSON con la clave `level`. Cloud Logging lee la severidad del campo `severity`, así que las líneas llegarán sin severidad propia. Para buscar una petición basta con `jsonPayload.request_id="<id>"`.

## Lo que falta (necesita credenciales o trabajo del autor)

- Proyecto de Neon: pendiente: no hay cuenta de Neon en esta sesión. Debe crearse en `aws-us-east-1`, y su cadena (`sslmode=require&channel_binding=require`) se guarda como secreto `RADAR_DEMO_DATABASE_URL` del entorno `demo` y como secreto `radar-demo-database-url` de Secret Manager. La cadena tiene que ser la del host directo, no la del que termina en `-pooler`, que la consola de Neon ofrece por omisión: la ingesta se protege con un candado de sesión (`pg_try_advisory_lock`) que un pooler en modo transacción no conserva entre sentencias.
- Proyecto de Google Cloud: pendiente: no hay credenciales de Google Cloud. Faltan la cuenta de facturación con alerta de presupuesto, las API `run`, `artifactregistry`, `secretmanager` e `iamcredentials`, el repositorio `radar` de Artifact Registry en `us-east1` con limpieza a 3 versiones y la cuenta de servicio de ejecución con `roles/secretmanager.secretAccessor`. La cuenta de despliegue necesita `roles/run.admin`, `roles/artifactregistry.writer` y `roles/iam.serviceAccountUser` sobre la de ejecución. La federación de identidad (Workload Identity) no basta con limitarse a este repositorio: cualquier flujo de cualquier rama con `id-token: write` obtendría el token. El proveedor debe llevar una condición de atributo que exija el repositorio y el entorno protegido, por ejemplo `assertion.repository == '<dueño>/secop-radar' && assertion.environment == 'demo'`.
- Entorno `demo` en GitHub: pendiente: el repositorio no tiene remoto. Debe crearse protegido, con despliegue solo desde `main`, los secretos `RADAR_DEMO_DATABASE_URL`, `GCP_WORKLOAD_IDENTITY_PROVIDER`, `GCP_SERVICE_ACCOUNT` y el opcional `RADAR_SOCRATA_APP_TOKEN`, y las variables `GCP_PROJECT_ID`, `GCP_REGION` y `GCP_RUNTIME_SERVICE_ACCOUNT`. `RADAR_DEMO_URL` va como variable del repositorio, porque `probe.yml` la lee sin entrar al entorno.
- Primer despliegue, carga inicial (`ingest-demo.yml` manual con `since` de 24 meses atrás), búsqueda en la URL pública y `request_id` en Cloud Logging: pendiente: dependen de todo lo anterior.
