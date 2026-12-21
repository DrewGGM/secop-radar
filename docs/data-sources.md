# Fuentes de datos

Inventario de los conjuntos de datos de SECOP que usa el proyecto, con lo que se midió directamente contra la API y lo que queda por confirmar. Las cifras cambian a diario; todas llevan fecha.

Convención de evidencia usada en toda la documentación:

| Marca | Significado |
|---|---|
| **[V]** | Leído directamente en la fuente primaria (página del proveedor o respuesta de la API) en la fecha indicada |
| **[S]** | Fuente secundaria o resumen de búsqueda; no confirmado en la fuente primaria |
| **[C]** | Cálculo propio a partir de cifras [V] |
| **[A]** | Supuesto; está en el índice de supuestos de [prd.md](prd.md#índice-de-supuestos) con su prueba de falsación |

## 1. Conjuntos en datos.gov.co

Todos los conjuntos son publicados por la Agencia Nacional de Contratación Pública - Colombia Compra Eficiente, declaran frecuencia de actualización "Diaria" y licencia **Creative Commons Attribution-ShareAlike 4.0** en sus metadatos. Metadatos leídos en `https://www.datos.gov.co/api/views/<id>.json` y conteos con `https://www.datos.gov.co/resource/<id>.json?$select=count(*)` el 2026-11-19 **[V]**.

| ID | Nombre | Filas (2026-11-19) | Columnas | Uso en el proyecto |
|---|---|---|---|---|
| [`p6dx-8zbt`](https://www.datos.gov.co/api/views/p6dx-8zbt.json) | SECOP II - Procesos de Contratación | 9.055.173 | 60 | Procesos abiertos para emparejamiento; conteo de oferentes por proceso |
| [`jbjy-vk9h`](https://www.datos.gov.co/api/views/jbjy-vk9h.json) | SECOP II - Contratos Electrónicos | 5.720.988 | 95 | Corpus histórico: contratos similares, red de proveedores, tablas para consultas estructuradas |
| [`hgi6-6wh3`](https://www.datos.gov.co/api/views/hgi6-6wh3.json) | Proponentes por Proceso SECOP II | 2.379.104 | 9 | Aristas "ofertó en" del grafo; co-oferentes |
| [`qmzu-gj57`](https://www.datos.gov.co/api/views/qmzu-gj57.json) | SECOP II - Proveedores Registrados | 1.635.868 | 26 | Atributos de proveedor (pyme, ubicación, categoría principal) |
| [`wi7w-2nvm`](https://www.datos.gov.co/api/views/wi7w-2nvm.json) | SECOPII - Ofertas Por Proceso 2025_2026 | 33.702.113 | 16 | Fuera de alcance en v1 (ver "Diferido") |
| [`f789-7hwg`](https://www.datos.gov.co/api/views/f789-7hwg.json) | SECOP I - Procesos de Compra Pública | 6.487.536 | 79 | Fuera de alcance en v1 |
| [`rpmr-utcd`](https://www.datos.gov.co/api/views/rpmr-utcd.json) | SECOP Integrado | 23.050.190 | 22 | Fuera de alcance en v1; candidato para extender cobertura a SECOP I con esquema reducido |

Decisión de alcance: v1 usa solo SECOP II (los cuatro primeros conjuntos). SECOP I y el conjunto integrado tienen otro esquema e identificadores, y añadirlos multiplica el trabajo de normalización sin cambiar ninguna de las mediciones que el proyecto quiere publicar.

## 2. Lo que se midió sobre los datos (2026-11-19) [V]

Consultas SoQL de agregación ejecutadas contra la API. Los porcentajes son cálculo propio **[C]**.

**Contratos (`jbjy-vk9h`) por tipo de documento del proveedor**

| `tipodocproveedor` | Contratos | % |
|---|---|---|
| Cédula de Ciudadanía | 4.828.741 | 84,4 % |
| NIT | 862.437 | 15,1 % |
| Otro / No Definido / Cédula de Extranjería / PPT / Pasaporte / Tarjeta de Identidad | 29.601 | 0,5 % |

Consecuencia de diseño: cinco de cada seis contratos son con personas naturales identificadas por cédula. Eso decide la política de privacidad ([ADR-0004](adr/ADR-0004-privacidad-por-construccion.md)) y reduce a unos 0,86 millones los contratos que pueden mostrarse con nombre de proveedor en la instancia pública.

**Contratos por modalidad**

| Modalidad | Contratos |
|---|---|
| Contratación directa | 4.364.678 (76,3 %) |
| Contratación régimen especial | 771.227 |
| Mínima cuantía | 315.552 |
| Contratación Directa (con ofertas) | 73.369 |
| Selección Abreviada de Menor Cuantía | 58.777 |
| Selección abreviada subasta inversa | 48.921 |
| Contratación régimen especial (con ofertas) | 46.032 |
| Concurso de méritos abierto | 15.973 |
| Licitación pública | 14.682 |
| Licitación pública Obra Publica | 8.817 |

Consecuencia: la señal "único oferente" solo tiene sentido en modalidades competitivas (unos 582.000 contratos sumando las ocho últimas filas de la tabla **[C]**); en contratación directa no hay competencia por definición.

**Procesos (`p6dx-8zbt`)**

| Medición | Valor |
|---|---|
| Filas con `estado_de_apertura_del_proceso = 'Abierto'` | 8.227.948 |
| Filas con `estado_de_apertura_del_proceso = 'Cerrado'` | 827.225 |
| Filas con `fecha_de_recepcion_de` posterior al 2026-11-19 | 4.053 |
| Filas con `fecha_de_publicacion_del` posterior al 2026-11-12 (7 días) | 20.570 |

Procesos con recepción de ofertas futura, por modalidad: Selección Abreviada de Menor Cuantía 1.174 · Mínima cuantía 928 · Subasta inversa 694 · Licitación pública 330 · Solicitud de información a los Proveedores 233 · Licitación pública Obra Publica 227 · Concurso de méritos abierto 226 · Régimen especial (con ofertas) 146.

Consecuencias:

- El campo `estado_de_apertura_del_proceso` no sirve para saber qué está abierto (marca "Abierto" el 91 % del histórico). La definición operativa de **proceso abierto** es `fecha_de_recepcion_de > ahora`.
- El conjunto de procesos abiertos es de **miles, no de millones**. El emparejamiento con perfiles no necesita un índice aproximado: una búsqueda exacta sobre unos 4.000 a 20.000 vectores es suficiente. La escala de millones se ejercita en el corpus histórico de contratos, no en el emparejamiento.

**Observaciones sobre una muestra de filas**

- Identificadores: contratos `CO1.PCCNTR.*`; el campo `proceso_de_compra` del contrato tiene forma `CO1.BDOS.*`; el `id_del_proceso` del conjunto de procesos tiene forma `CO1.REQ.*`. La llave para unir contrato con proceso es, según la forma de los valores, `contratos.proceso_de_compra = procesos.id_del_portafolio` **[A]** (A-7); se confirma midiendo cobertura en T-014.
- `codigo_principal_de_categoria` usa el formato `V1.<código UNSPSC de 8 dígitos>` y puede valer `UNSPECIFIED`.
- `id_contrato` vale `No definido` en procesos sin contrato.
- Los dos contratos de la muestra tenían objetos de 310 y 321 caracteres. No es un promedio; la distribución de longitudes se mide en T-009.

## 3. Columnas sensibles presentes en los conjuntos [V]

Nombres de columna leídos en los metadatos. Ninguna de estas columnas se descarga ni se almacena, salvo las marcadas como "solo en tránsito".

| Conjunto | Columnas | Tratamiento |
|---|---|---|
| Contratos | `nombre_del_banco`, `tipo_de_cuenta`, `n_mero_de_cuenta` | Nunca se piden a la API |
| Contratos | `domicilio_representante_legal`, `g_nero_representante_legal`, `nacionalidad_representante_legal`, `tipo_de_identificaci_n_representante_legal` | Nunca se piden |
| Contratos | `nombre_ordenador_del_gasto`, `nombre_supervisor`, `nombre_ordenador_de_pago` y sus tipos y números de documento | Nunca se piden |
| Contratos | `identificaci_n_representante_legal`, `documento_proveedor` | Solo en tránsito: se transforman en memoria (ver §4) y el valor en claro nunca se escribe en disco ni en la base |
| Proveedores | `telefono`, `fax`, `correo`, `direccion`, `sitio_web`, `ubicacion`, `telefono_representante_legal`, `correo_representante_legal` | Nunca se piden |
| Proveedores | `n_mero_doc_representante_legal`, `nit` | Solo en tránsito |
| Procesos, Proponentes | `nit_del_proveedor_adjudicado`, `nit_proveedor` | Solo en tránsito |

## 4. Lista de columnas permitidas por conjunto

La ingesta construye el parámetro `$select` exclusivamente con estas listas. Una columna que no esté aquí no llega al sistema. Cambiar una lista exige modificar [ADR-0004](adr/ADR-0004-privacidad-por-construccion.md).

**`jbjy-vk9h` (contratos):** `id_contrato`, `referencia_del_contrato`, `proceso_de_compra`, `estado_contrato`, `nombre_entidad`, `nit_entidad`, `codigo_entidad`, `departamento`, `ciudad`, `orden`, `sector`, `codigo_de_categoria_principal`, `descripcion_del_proceso`, `objeto_del_contrato`, `tipo_de_contrato`, `modalidad_de_contratacion`, `justificacion_modalidad_de`, `fecha_de_firma`, `fecha_de_inicio_del_contrato`, `fecha_de_fin_del_contrato`, `duraci_n_del_contrato`, `dias_adicionados`, `valor_del_contrato`, `origen_de_los_recursos`, `destino_gasto`, `es_grupo`, `es_pyme`, `urlproceso`, `ultima_actualizacion`, `codigo_proveedor`, `tipodocproveedor`\*, `documento_proveedor`\*, `proveedor_adjudicado`\*, `nombre_representante_legal`\*, `identificaci_n_representante_legal`\*.

**`p6dx-8zbt` (procesos):** `id_del_proceso`, `referencia_del_proceso`, `id_del_portafolio`, `entidad`, `nit_entidad`, `codigo_entidad`, `departamento_entidad`, `ciudad_entidad`, `ordenentidad`, `nombre_del_procedimiento`, `descripci_n_del_procedimiento`, `fase`, `estado_del_procedimiento`, `estado_resumen`, `modalidad_de_contratacion`, `precio_base`, `duracion`, `unidad_de_duracion`, `fecha_de_publicacion_del`, `fecha_de_ultima_publicaci`, `fecha_de_recepcion_de`, `fecha_de_apertura_de_respuesta`, `proveedores_invitados`, `respuestas_al_procedimiento`, `proveedores_unicos_con`, `numero_de_lotes`, `adjudicado`, `id_adjudicacion`, `fecha_adjudicacion`, `valor_total_adjudicacion`, `codigo_principal_de_categoria`, `categorias_adicionales`, `tipo_de_contrato`, `subtipo_de_contrato`, `urlproceso`, `codigoproveedor`, `nit_del_proveedor_adjudicado`\*, `nombre_del_proveedor`\*.

**`hgi6-6wh3` (proponentes):** `id_procedimiento`, `fecha_publicaci_n`, `nit_entidad`, `codigo_entidad`, `codigo_proveedor`, `nit_proveedor`\*, `proveedor`\*.

**`qmzu-gj57` (proveedores):** `codigo`, `es_entidad`, `es_grupo`, `esta_activa`, `fecha_creacion`, `codigo_categoria_principal`, `descripcion_categoria_principal`, `departamento`, `municipio`, `tipo_empresa`, `espyme`, `nit`\*, `nombre`\*, `nombre_representante_legal`\*, `n_mero_doc_representante_legal`\*.

\* Columnas transformadas en tránsito:

| Regla | Detalle |
|---|---|
| Clasificación de persona | Un proveedor es **persona jurídica** solo si su documento es de tipo NIT, tiene 9 dígitos y empieza por 8 o 9 **[A]** (A-8). Cualquier otro caso, incluido el dato ausente, se trata como **persona natural** (denegar por defecto) |
| Documento de persona jurídica | Se conserva el NIT en claro: identifica a una empresa, no a una persona |
| Documento de persona natural | Se sustituye por `HMAC-SHA256(clave, "nat" ‖ "" ‖ número)`, con el tipo siempre vacío para que la misma persona tenga el mismo seudónimo en todos los conjuntos ([ADR-0004](adr/ADR-0004-privacidad-por-construccion.md) §3); nombre descartado |
| Representante legal | Solo se conserva para personas jurídicas: nombre en claro, identificador sustituido por `HMAC-SHA256(clave, "rep" ‖ "" ‖ número)` |

## 5. Acceso a la API

| Hecho | Evidencia |
|---|---|
| Sin token de aplicación, las peticiones comparten una cuota por dirección IP y pueden ser limitadas | **[V]** 2026-11-19, [dev.socrata.com/docs/app-tokens.html](https://dev.socrata.com/docs/app-tokens.html) |
| Con token de aplicación no se limita la tasa, salvo tráfico abusivo; el límite se señala con HTTP 429 | **[V]** misma página |
| El token se envía en la cabecera `X-App-Token` | **[V]** misma página |
| Tamaño máximo de página (`$limit`) | **[A]** (A-5): la página de paginación de la documentación devolvió 404; se usa 50.000 y se mide en T-009 |
| Existe exportación completa en CSV por conjunto | **[A]** (A-6): no probado; alternativa si la paginación resulta lenta |

La ingesta siempre pagina con `$order` sobre una llave estable (`id_contrato`, `id_del_proceso`) y usa las columnas `ultima_actualizacion` (contratos) y `fecha_de_ultima_publicaci` (procesos) como marca de agua incremental.

## 6. Condiciones de uso

| Hecho | Evidencia |
|---|---|
| Cada conjunto declara licencia CC BY-SA 4.0 en sus metadatos | **[V]** 2026-11-19, metadatos de la API |
| Los términos del portal (versión de 2021) permiten uso, transformación y redistribución, también comercial; exigen citar "Fuente: Portal de Datos Abiertos www.datos.gov.co" y la fecha de última actualización cuando el conjunto la incluye; prohíben "desnaturalizar el sentido de los datos"; el uso es por cuenta y riesgo del usuario | **[V]** 2026-11-19, [herramientas.datos.gov.co/terminos](https://herramientas.datos.gov.co/terminos) |
| Los términos no mencionan acceso automatizado ni límites de API | **[V]** misma página |

Obligaciones que el proyecto asume:

1. Toda pantalla y toda respuesta de la API que muestre datos incluye la atribución y la fecha de última actualización (FR-4).
2. Cualquier dato redistribuido en el repositorio (muestras, conjuntos etiquetados que contengan texto de los contratos) se publica bajo CC BY-SA 4.0 con la atribución. El código es MIT; los datos no.
3. Las señales de riesgo se presentan con su evidencia y sin calificativos, para no desnaturalizar el dato (FR-16).

## 7. Riesgo de la fuente: el nuevo SECOP

Colombia Compra Eficiente anunció una plataforma nueva que reemplaza a las actuales. La página oficial (publicada el 2025-02-13) dice que no habrá migración masiva de datos, que los contratos y procesos existentes permanecen en sus plataformas originales hasta terminar, que las plataformas anteriores quedarán solo para consulta y que ambos sistemas coexistirán durante la transición; el cronograma publicado ubica la implementación de los procesos restantes entre julio y noviembre de 2026 **[V]** 2026-11-19, [operaciones.colombiacompra.gov.co/ciudadanos/nuevo-secop](https://operaciones.colombiacompra.gov.co/ciudadanos/nuevo-secop).

La página no dice nada sobre la continuidad de los datos abiertos ni confirma el estado real del despliegue. Los conjuntos de SECOP II seguían actualizándose el 2026-11-19 (fechas de `rowsUpdatedAt` de ese día) **[V]**. Queda como pregunta abierta Q-3 y como riesgo R-3: si los procesos nuevos migran a otro conjunto, el emparejamiento se queda sin datos frescos aunque el histórico siga disponible. Mitigación: los identificadores de conjunto viven en configuración y la ingesta detecta cambios de esquema y caídas de volumen.

## 8. Diferido

| Fuente | Por qué puede esperar | Qué lo forzaría |
|---|---|---|
| Ofertas por proceso (`wi7w-2nvm`, 33,7 millones de filas) | El conjunto de proponentes ya da quién ofertó; el valor de cada oferta no interviene en ninguna medición de v1 | Una pregunta del conjunto de investigación que requiera valores ofertados |
| SECOP I y SECOP Integrado | Otro esquema; duplica la normalización | Usuarios que pidan historia anterior a SECOP II |
| Documentos adjuntos de los procesos (pliegos en PDF) | No están en los datos abiertos tabulares; exige rastrear el portal transaccional | Evidencia de que el título y la descripción no bastan para emparejar (análisis de fallos del ciclo 2) |
