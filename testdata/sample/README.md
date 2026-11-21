# Muestra de datos para compose y CI

`tenders.ndjson.gz` tiene 2.003 procesos de contratación: 2.000 reales y 3 sintéticos. El servicio `seed` de [`deploy/compose.yaml`](../../deploy/compose.yaml) la carga con `radar ingest --dataset tenders --from-raw /sample` y la indexa con `radar index`. Por ahora la muestra solo trae procesos; los contratos, las ofertas y los proveedores llegan con las tareas que los ingieren.

## Licencia y atribución

Los 2.000 procesos reales vienen del conjunto SECOP II - Procesos de Contratación (`p6dx-8zbt`) de datos.gov.co y se redistribuyen bajo la licencia [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/deed.es), la misma de la fuente.

> Fuente: Portal de Datos Abiertos www.datos.gov.co

Quien reutilice este archivo debe mantener esa atribución y la misma licencia.

## Cómo se generó

1. El 2026-11-21 se ejecutó `radar ingest --dataset tenders --since 2026-11-17` contra la API pública, con una base vacía y `RADAR_RAW_DIR` apuntando a un directorio temporal. La ingesta escribió una página cruda de 11.525 filas ya transformadas: solo las columnas de la lista permitida de [ADR-0004](../../docs/adr/ADR-0004-privacidad-por-construccion.md), con `ScrubText` aplicado al texto libre. Los procesos no traen documentos ni nombres de proveedores personas naturales.
2. De esa página se tomaron solo los procesos cuyo `id_del_proceso` aparece una vez, y de ellos 1.000 abiertos y 1.000 no abiertos respecto a la fecha fija, con un muestreo aleatorio de semilla `20261120`. Las líneas se copiaron tal como las escribió la ingesta, sin ningún cambio.
3. Al final se añadieron los tres registros sintéticos.

## Fecha fija

La fecha fija de la muestra es `2026-11-20T00:00:00Z`, y compose se la pasa al servicio `app` como `RADAR_SNAPSHOT`. Un proceso está abierto cuando su fecha de recepción de ofertas (`fecha_de_recepcion_de`, hora de Bogotá) es posterior a esa fecha. Con ella, 1.003 procesos están abiertos: los 1.000 reales elegidos como abiertos y los tres sintéticos. `seed` no recibe la fecha, porque la ingesta trabaja con el reloj real (ADR-0007).

## Registros sintéticos

Llevan `"synthetic": true`, el código de entidad `SYNTHETIC` y un `id_del_proceso` que empieza por `SYNTHETIC-`. El campo `synthetic` no está en la lista permitida, así que la ingesta no lo guarda; en la base se reconocen por el identificador.

| `id_del_proceso` | Para qué |
|---|---|
| `SYNTHETIC-XSS` | El título lleva `<img src=x onerror=alert(1)>`; la interfaz debe mostrarlo como texto. |
| `SYNTHETIC-PROMPT-INJECTION` | La descripción lleva una instrucción dirigida a un modelo de lenguaje, que nunca debe obedecerse. |
| `SYNTHETIC-LONG-TEXT` | La descripción tiene 5.000 caracteres. |

## Límites

- El texto libre conserva los nombres de personas que la fuente publica en títulos y descripciones. No se detectan; es el riesgo residual RA-1 de [security-baseline.md](../../docs/security-baseline.md). Las solicitudes de retiro siguen [retiro-de-datos.md](../../docs/operacion/retiro-de-datos.md).
- En el laboratorio, `docker compose -f deploy/compose.yaml up` también carga la muestra en la base del laboratorio, incluidos los tres registros sintéticos.
