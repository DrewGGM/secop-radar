---
artifact: prd
version: 0.1.0
created: 2026-11-19
status: complete
---

# secop-radar — Especificación de producto

Las marcas **[V]**, **[S]**, **[C]** y **[A]** se definen en [data-sources.md](data-sources.md).

## Overview

### Planteamiento del problema

La contratación pública colombiana se publica como datos abiertos, pero encontrar algo en ella sigue siendo trabajo manual:

- **Para una pyme proveedora**, saber qué procesos le convienen exige revisar a diario un flujo de unas 20.000 filas nuevas por semana en el conjunto de procesos de SECOP II, de las cuales solo unas 4.000 tienen recepción de ofertas abierta en un momento dado **[V]** ([data-sources.md §2](data-sources.md)). El filtro disponible es por código de categoría y palabra clave. El código puede venir vacío (`UNSPECIFIED` en la muestra observada **[V]**) y las palabras del objeto contractual rara vez coinciden con las que la empresa usa para describirse.
- **Para quien investiga** (periodistas, equipos de cumplimiento), las preguntas interesantes cruzan tablas: qué proveedores comparten representante legal, en qué entidades se repiten adjudicaciones con un único oferente, qué contratos se parecen entre entidades distintas. Responderlas hoy significa descargar millones de filas y escribir consultas a mano.

La consecuencia es la misma en ambos casos: la información es pública pero no es encontrable, y quien no tiene tiempo o habilidades de análisis de datos se queda fuera. No se encontraron cifras de cuántas pymes dejan de ofertar por esta razón; el tamaño del dolor es un supuesto (A-1).

### Por qué ahora

1. Los datos están disponibles, con actualización diaria y licencia que permite reutilización comercial **[V]**.
2. Ya existe oferta comercial de alertas con resúmenes automáticos, lo que indica demanda: El País Licita cobra desde 60.800 COP/mes (plan Alertas) y 160.000 COP/mes (plan Pro), en modalidad anual antes de IVA **[V]** 2026-11-19, [elpais.com.co](https://www.elpais.com.co/licita/el-estado-colombiano-abre-sus-puertas-como-encontrar-oportunidades-de-negocio-con-la-plataforma-el-pais-licita-2857.html). Ninguna de las ofertas encontradas publica una medición de la calidad de sus coincidencias.
3. El proyecto es la pieza de portafolio del autor para un perfil de ingeniería de IA: lo que se evalúa en ese contexto es la evidencia (conjunto etiquetado, tabla con línea base, análisis de fallos, costo por consulta), no la interfaz.

### Resumen de la solución

Un buscador y un agente investigador sobre los datos abiertos de SECOP II con dos capacidades de cara al usuario:

- **Emparejar**: la empresa describe a qué se dedica; el sistema le devuelve los procesos abiertos que le sirven, ordenados y con la razón de cada coincidencia, y le avisa cuando aparecen nuevos.
- **Investigar**: redes de proveedores, adjudicaciones repetidas con único oferente, contratos similares entre entidades y preguntas en lenguaje natural sobre las tablas, siempre con la evidencia enlazada al registro oficial.

Todo lo que el sistema afirma hacer bien se publica medido: calidad contra una línea base, costo y latencia por consulta.

### Usuarios objetivo

| Tipo | Rol y trabajo que hace |
|---|---|
| **Primario** | Dueño o encargado comercial de una pyme proveedora del Estado que quiere enterarse de los procesos que le sirven sin revisar el portal a diario |
| **Primario** | Periodista de datos o analista de cumplimiento que necesita perfilar a un proveedor o a una entidad antes de publicar o de aprobar una relación comercial |
| **Secundario** | Persona que revisa el repositorio para evaluar al autor: quiere ver el problema, la tabla de resultados y poder ejecutar el sistema con un comando |
| **Secundario** | Desarrollador que conecta sus propias herramientas de IA a la búsqueda mediante el servidor de herramientas |
| **Adverso** | Visitante que intenta agotar el presupuesto de la demo, extraer datos personales o hacer que el sistema acuse a alguien sin evidencia |

### Apetito

Cuatro ciclos de seis semanas, a 8-10 horas semanales (entre 190 y 240 horas en total). Tiempo fijo, alcance variable: cada ciclo termina con algo publicable y, si el trabajo de un ciclo no cabe, se recorta alcance según el orden de recorte de [plan/README.md](plan/README.md); no se alarga el ciclo.

## Goals & Success Metrics

### Objetivos (en orden)

1. Publicar una tabla de resultados creíble: conjunto etiquetado, línea base, ablación, costo y latencia por consulta.
2. Que una pyme encuentre procesos relevantes mejor que con el filtro por código y palabra clave.
3. Que una investigación de varios pasos produzca una respuesta verificable, con cada afirmación enlazada a registros oficiales.
4. Que la demo pública siga viva sin costo y sin exponer datos personales.

### Métricas de éxito

Las líneas base que dicen "se mide" son el valor que obtenga la variante de referencia sobre el mismo conjunto etiquetado; se registran en el archivo de resultados antes de medir cualquier otra variante.

| ID | Métrica | Línea base | Objetivo | Plazo |
|---|---|---|---|---|
| SM-1 | nDCG@10 del emparejamiento perfil → procesos abiertos, partición de prueba | Filtro por código UNSPSC + palabra clave (se mide en T-025) | Línea base + 10 puntos absolutos | Fin del ciclo 2 (2027-02-14) |
| SM-2 | Recall@10 de la búsqueda con vectores binarios y reordenamiento respecto a la búsqueda exacta, sobre el corpus de contratos | Búsqueda exacta con precisión completa = 1,00 | ≥ 0,95 usando ≤ 640 bytes de vectores por texto (menos de 1/6 del vector completo de 4.096 bytes) | Fin del ciclo 1 (2027-01-03) sobre 100.000 textos; fin del ciclo 2 sobre el corpus completo |
| SM-3 | Exactitud de ejecución de las consultas estructuradas, partición de prueba | Generación en un solo intento sin ejemplos (se mide en T-034) | ≥ 80 % | Fin del ciclo 3 (2027-03-28) |
| SM-4 | Tasa de éxito del agente investigador en tareas con respuesta verificable, partición de prueba | Respuesta en un solo paso con la misma búsqueda (se mide en T-037) | ≥ 70 %, con 100 % de las afirmaciones citadas | Fin del ciclo 4 (2027-05-09) |
| SM-5 | Costo mediano por consulta | 0 (no existe) | Búsqueda ≤ 0,0001 USD; investigación ≤ 0,02 USD | Reportado en cada ciclo |
| SM-6 | Latencia p95 con el servicio ya activo | 0 (no existe) | Búsqueda ≤ 1,5 s; investigación ≤ 30 s | Reportado en cada ciclo |
| SM-7 | Adopción: perfiles creados por personas ajenas al autor en la demo | 0 | ≥ 5 en los 60 días siguientes a publicar el ciclo 2 | 2027-04-15 |

### Contramétricas

| ID | Métrica | No debe superar | Contrapesa |
|---|---|---|---|
| SM-C1 | Abstenciones del agente en preguntas que sí tienen respuesta en los datos | 15 % de las tareas respondibles | SM-4: se puede citar todo y no equivocarse nunca absteniéndose siempre |
| SM-C2 | Campos de la lista prohibida o identificadores de persona natural presentes en la base o en una respuesta | 0 | SM-4 y la riqueza del grafo: más datos personales darían mejores redes |
| SM-C3 | Ejecuciones sobre la partición de prueba de cada conjunto | 3 por conjunto, todas registradas | SM-1, SM-3, SM-4: ajustar contra la prueba infla los números |
| SM-C4 | Costo mediano por consulta de la variante que se reporta como mejor | Los topes de SM-5 | SM-1 y SM-4: una variante más cara casi siempre puntúa mejor |
| SM-C5 | Señales de riesgo mostradas sin enlace a su evidencia | 0 | El atractivo de la función de investigación |

### No-objetivos

- **No es un sistema de detección de fraude ni de corrupción.** Muestra patrones verificables en datos públicos; no califica conductas.
- **No presenta ofertas ni interactúa con el portal transaccional.** Enlaza al proceso oficial y ahí termina.
- **No perfila personas naturales.** La instancia pública no permite buscar ni listar contratistas individuales.
- **No es un producto comercial en esta etapa.** No hay cobro, cuentas de usuario ni soporte; la sección de monetización son hipótesis.
- **No cubre SECOP I ni la Tienda Virtual del Estado** en v1.

## User Stories

| ID | Historia | Prioridad | Por qué esta prioridad | Prueba independiente |
|---|---|---|---|---|
| US-1 | Como encargado comercial de una pyme, quiero buscar procesos abiertos con mis propias palabras y filtros, para encontrar oportunidades sin conocer los códigos de categoría | P0 | Es la rebanada mínima con valor y recorre todos los componentes | Con solo esta historia, una persona escribe "mantenimiento de aires acondicionados en Antioquia" y obtiene procesos abiertos con enlace al portal |
| US-2 | Como encargado comercial, quiero guardar el perfil de mi empresa y ver las coincidencias ordenadas con su razón, para decidir en minutos qué revisar | P0 | Es la capacidad (a) completa y la que produce la métrica titular SM-1 | Crear un perfil y obtener una lista ordenada con razones, sin las demás historias |
| US-3 | Como encargado comercial, quiero recibir aviso de los procesos nuevos que coinciden con mi perfil, para no tener que volver a buscar | P1 | Convierte la búsqueda en hábito; no cambia ninguna métrica de calidad | Tras una actualización diaria, el feed del perfil muestra solo procesos nuevos |
| US-4 | Como analista, quiero ver contratos parecidos a uno dado en otras entidades, para comparar precios y objetos | P1 | Ejercita la escala de millones y la cuantización (SM-2) | Dado un contrato, obtener diez similares de otras entidades |
| US-5 | Como periodista, quiero ver la red de un proveedor (representantes compartidos, co-oferentes) y las adjudicaciones con único oferente de una entidad, para decidir si hay una historia | P0 | Es la capacidad (b); sin ella el proyecto es solo un buscador | Abrir la ficha de un proveedor y ver su red a dos saltos con la evidencia de cada arista |
| US-6 | Como analista, quiero preguntar en lenguaje natural sobre las tablas y ver la consulta ejecutada, para obtener cifras sin escribir consultas y poder verificarlas | P0 | Produce SM-3 y es la herramienta que hace verificable al agente | Preguntar "valor total contratado por la Alcaldía de X en 2025" y recibir la cifra, la consulta y el número de filas |
| US-7 | Como periodista, quiero plantear una pregunta de varios pasos y recibir una respuesta con citas y la traza de lo que se consultó, para auditar cómo se llegó a ella | P1 | Depende de US-1, US-5 y US-6; produce SM-4 | Una pregunta que exige dos herramientas recibe respuesta citada y traza |
| US-8 | Como desarrollador, quiero usar la búsqueda desde mi propio cliente de IA mediante un servidor de herramientas, para integrarla en mi flujo | P2 | Reutiliza lo anterior; aporta una señal distinta al portafolio | Un cliente estándar lista las herramientas y ejecuta una búsqueda |
| US-9 | Como persona que revisa el repositorio, quiero reproducir la tabla de resultados y levantar el sistema con un comando, para comprobar que lo publicado es cierto | P0 | Sin esto las cifras son una afirmación, no una evidencia | En una máquina limpia, un comando levanta el sistema con datos de muestra y otro regenera una fila de la tabla |

## Scope

- **Dentro:** ingesta diaria de cuatro conjuntos de SECOP II; búsqueda de procesos abiertos; perfiles y coincidencias; alertas por feed; contratos similares; ficha y red de proveedores (personas jurídicas); señales con evidencia; consultas en lenguaje natural de solo lectura; agente investigador con citas y traza; servidor de herramientas de solo lectura; arnés de evaluación con cuatro conjuntos etiquetados; demo pública con tope de gasto; ejecución local con un comando.
- **Fuera:** cuentas con contraseña; pagos; envío de correo; SECOP I, SECOP Integrado y Tienda Virtual; lectura de pliegos en PDF; resolución difusa de nombres de proveedores; búsqueda de personas naturales; comparación de valores ofertados; aplicación móvil; interfaz en inglés.
- **Futuro (y por qué espera):** alertas por correo o WhatsApp (requiere dominio, entregabilidad y tratamiento de un dato personal de contacto; solo tiene sentido con usuarios reales); pliegos en PDF (solo si el análisis de fallos muestra que título y descripción no bastan); SECOP I (solo si alguien pide historia anterior); cobro (solo si SM-7 se cumple).

### Decisiones tomadas de antemano sobre los temas que pueden comerse el presupuesto

| Tema | Decisión |
|---|---|
| Resolución de entidades | Los proveedores se identifican por código de proveedor y documento. No se fusionan nombres parecidos. Los errores de identidad que eso deje se miden en una muestra y se reportan como limitación |
| Etiquetado | Etiqueta el autor, con profundidad de *pool* de 20 por consulta y escala de tres niveles. El tope es 12 horas por conjunto; si no alcanza, se reduce el número de consultas, no la calidad del protocolo |
| "BM25 de verdad" dentro de la base de datos | La instancia pública usa la búsqueda de texto nativa; BM25 se mide en el laboratorio como una fila más de la ablación. No se instala nada que el alojamiento gratuito no soporte |
| Grafo con extracción por modelo de lenguaje | No. El grafo sale de llaves estructuradas; los resúmenes se generan al consultar |
| Alojamiento del corpus completo | El corpus de millones vive en el laboratorio local. La instancia pública aloja una porción que cabe en la capa gratuita |
| Calidad del español en modelos de reordenamiento | Es una hipótesis a medir. Si el reordenamiento no mejora, se publica ese resultado y se desactiva |
| Proveedor del modelo de lenguaje | Se elige por la tabla de costo contra calidad sobre el conjunto de desarrollo, no por preferencia |

## Solution Design

### Requisitos funcionales

Los términos en **negrita** están en el [glosario](#glosario) y se usan siempre con ese significado.

**Datos**

- `FR-1` Cuando termina la actualización diaria, el sistema tendrá disponibles los **procesos** y **contratos** de SECOP II creados o modificados desde la actualización anterior. Repetir una actualización no duplica ni altera registros.
- `FR-2` El sistema solo incorporará las columnas de la lista permitida de [data-sources.md §4](data-sources.md). Los datos bancarios, domicilios, género, nacionalidad, teléfonos, correos y los datos de ordenadores del gasto y supervisores no se solicitan a la fuente.
- `FR-3` El sistema almacenará a los **proveedores** persona natural con un identificador seudonimizado y sin nombre. Los números de identificación de personas naturales y de **representantes legales** no se escribirán en claro en ningún almacenamiento.
- `FR-4` Toda vista o respuesta que muestre datos incluirá la atribución de la fuente y la fecha de la última actualización incorporada.
- `FR-5` Si la fuente cambia de esquema o el volumen de una actualización cae por debajo del 20 % de la mediana de los últimos siete días, entonces el sistema marcará la actualización como fallida, conservará los datos anteriores y lo hará visible en el estado del servicio.

**Búsqueda**

- `FR-6` El sistema buscará **procesos abiertos** a partir de texto libre con filtros opcionales por departamento, rango de valor, modalidad, código de categoría y fecha de cierre.
- `FR-7` Cada resultado mostrará título, **entidad**, valor base, fecha de cierre, modalidad y enlace al registro oficial.
- `FR-8` La búsqueda combinará coincidencia léxica y semántica y reordenará los candidatos. Cada **variante** (solo léxica, solo semántica, combinada, combinada con reordenamiento) podrá ejecutarse por separado para medirla.
- `FR-9` Dado un **contrato**, el sistema devolverá contratos similares celebrados por otras entidades.

**Emparejamiento y alertas**

- `FR-10` Una persona podrá crear un **perfil** con descripción libre, códigos de categoría, departamentos y rango de valor, sin crear una cuenta y sin entregar datos personales. El sistema entregará un enlace secreto que es la única forma de acceder al perfil.
- `FR-11` Para un perfil, el sistema devolverá las **coincidencias** ordenadas, cada una con sus razones explícitas (términos compartidos, familia de categoría, región, rango de valor).
- `FR-12` Cuando termina la actualización diaria, el sistema registrará como **alerta** cada proceso abierto nuevo que coincida con un perfil, una sola vez por perfil y proceso, y la expondrá en un feed suscribible asociado al enlace secreto.
- `FR-13` El titular del enlace podrá eliminar el perfil; se eliminan también sus alertas.

**Red e investigación**

- `FR-14` El sistema mostrará la ficha de un proveedor persona jurídica: contratos, entidades con las que contrata, valor total y representantes legales por nombre.
- `FR-15` El sistema mostrará la red de un proveedor hasta dos saltos: proveedores que comparten representante legal y proveedores que ofertaron en los mismos procesos. Cada arista enlaza los registros que la sustentan.
- `FR-16` El sistema calculará **señales** por entidad y por proveedor: adjudicaciones con único oferente en modalidades competitivas, concentración de contratos de una entidad en un proveedor, y representante legal compartido entre oferentes del mismo proceso. Cada señal muestra su definición, su valor y los registros que la producen, y se redacta como hecho observado, sin calificativos.
- `FR-17` El sistema responderá preguntas en lenguaje natural sobre las tablas estructuradas mostrando la consulta ejecutada, el resultado, el número de filas y la fecha de los datos.
- `FR-18` Si una pregunta exige modificar datos, salir de las tablas permitidas o supera el costo máximo de ejecución, entonces el sistema la rechazará con un mensaje que explica el motivo y no ejecutará nada.
- `FR-19` El sistema responderá preguntas de varios pasos (una **investigación**) usando sus propias herramientas de búsqueda, red y consulta. Cada afirmación de la respuesta citará los identificadores de los registros que la sustentan; si no hay evidencia suficiente, la respuesta lo dirá en lugar de afirmar.
- `FR-20` Cada investigación guardará y mostrará su traza: herramientas llamadas, argumentos, resumen del resultado, tokens, costo y duración.

**Límites**

- `FR-21` Cada investigación tendrá un máximo de pasos y de costo. Mientras el gasto del día haya alcanzado el tope diario, el sistema deshabilitará las funciones con costo variable y responderá con un mensaje claro; la búsqueda léxica seguirá disponible.
- `FR-22` El sistema limitará las peticiones por origen; al superar el límite responderá indicando cuándo reintentar.

**Integración**

- `FR-23` El sistema expondrá un servidor de herramientas compatible con Model Context Protocol, de solo lectura, con búsqueda de procesos, búsqueda de contratos, ficha de proveedor, red de proveedor, señales de entidad y consulta estructurada. Las respuestas están paginadas y acotadas en tamaño, y los errores dicen qué corregir.

**Evaluación y reproducibilidad**

- `FR-24` Un comando regenerará la tabla de resultados (calidad, costo y latencia por variante) a partir de los **conjuntos etiquetados** versionados en el repositorio.
- `FR-25` Cada conjunto etiquetado tendrá protocolo de etiquetado escrito, partición de desarrollo y de prueba, y registro de cuántas veces se ejecutó la partición de prueba.
- `FR-26` Un comando levantará el sistema completo en una máquina con contenedores, con una muestra de datos, sin credenciales de terceros; sin credenciales, las funciones que dependen de modelos externos se muestran como no disponibles y el resto funciona.
- `FR-27` La instancia pública mostrará un canal de contacto para solicitar la corrección o el retiro de información, y el procedimiento de respuesta estará documentado.

### Criterios de aceptación

Cada requisito tiene al menos un escenario; los de borde están en la tabla siguiente.

| Requisito | Escenario principal | Escenario de error |
|---|---|---|
| FR-1 | Dado un día con registros modificados, cuando corre la actualización, entonces esos registros aparecen con sus valores nuevos | Dada la misma actualización ejecutada dos veces, entonces el número de registros no cambia |
| FR-2 | Dada cualquier petición a la fuente, entonces sus columnas son un subconjunto de la lista permitida | Dada una columna nueva en la fuente, entonces no se incorpora hasta que se añada a la lista |
| FR-3 | Dado un contrato con proveedor identificado por cédula, cuando se incorpora, entonces su proveedor queda sin nombre y con identificador seudonimizado | Dado un documento de tipo desconocido, entonces se trata como persona natural |
| FR-4 | Dada una respuesta con datos, entonces contiene la atribución y la fecha de actualización | Dada una base sin actualizaciones, entonces la fecha se muestra como "sin datos" y no se omite |
| FR-5 | Dada una actualización con el 10 % del volumen habitual, entonces se marca fallida y los datos previos permanecen | — |
| FR-6, FR-7 | Dada la consulta "suministro de papelería" con filtro de departamento, entonces todos los resultados son procesos abiertos de ese departamento con sus siete campos | Dada una consulta vacía, entonces 400 con el campo que falta |
| FR-8 | Dada la misma consulta con dos variantes, entonces cada respuesta declara qué variante la produjo | Dada una variante inexistente, entonces 400 con la lista de variantes válidas |
| FR-9 | Dado un contrato, entonces ninguno de los similares pertenece a la misma entidad | Dado un identificador inexistente, entonces 404 |
| FR-10 | Dado un perfil válido, entonces se devuelve un enlace secreto y el perfil no contiene datos de contacto | Dada una descripción de menos de 20 caracteres, entonces 400 |
| FR-11 | Dado un perfil, entonces cada coincidencia trae al menos una razón | Dado un enlace incorrecto, entonces 404 sin revelar si el perfil existe |
| FR-12 | Dados dos procesos nuevos coincidentes, cuando corre la actualización dos veces, entonces el feed contiene dos alertas | — |
| FR-13 | Dado un perfil eliminado, entonces su enlace responde 404 y no quedan alertas | — |
| FR-14, FR-15 | Dado un proveedor persona jurídica, entonces la ficha muestra contratos, entidades y red con enlaces de evidencia | Dado un proveedor persona natural, entonces 404 |
| FR-16 | Dada una entidad con adjudicaciones de único oferente, entonces la señal lista los procesos que la producen | Dada una señal sin registros, entonces no se muestra |
| FR-17 | Dada una pregunta de agregación, entonces la respuesta incluye consulta, resultado y número de filas | Dada una pregunta sin respuesta en las tablas, entonces se dice que no se puede responder |
| FR-18 | Dada la petición "borra los contratos de 2020", entonces se rechaza y nada se ejecuta | Dada una consulta de costo excesivo, entonces se rechaza antes de ejecutarla |
| FR-19, FR-20 | Dada una pregunta de dos pasos, entonces la respuesta cita registros y la traza muestra las dos herramientas | Dada una pregunta sin evidencia, entonces la respuesta declara que no hay evidencia |
| FR-21 | Dado el tope diario alcanzado, entonces una investigación nueva se rechaza con mensaje claro y la búsqueda léxica responde | Dada una investigación que alcanza su máximo de pasos, entonces termina con lo hallado y lo indica |
| FR-22 | Dado un origen que supera el límite, entonces 429 con el tiempo de espera | — |
| FR-23 | Dado un cliente estándar, entonces lista seis herramientas y ejecuta una búsqueda | Dado un argumento inválido, entonces el error nombra el argumento y el formato esperado |
| FR-24, FR-25 | Dado el repositorio, cuando se ejecuta el comando de evaluación, entonces se produce el archivo de resultados con una fila por variante | Dado un conjunto sin protocolo o sin partición, entonces el comando falla |
| FR-26 | Dada una máquina limpia, entonces un comando deja la búsqueda léxica respondiendo sobre la muestra | Sin credenciales, entonces las funciones con modelos externos se muestran como no disponibles |
| FR-27 | Dada la instancia pública, entonces el canal de contacto es visible desde cualquier ficha | — |

### Flujos principales

1. **Emparejar:** describir la empresa → ver coincidencias con razones → abrir el proceso oficial → suscribirse al feed.
2. **Perfilar un proveedor:** buscar por nombre o NIT → ficha → red a dos saltos → abrir los registros de una arista.
3. **Preguntar:** escribir la pregunta → ver respuesta, consulta ejecutada y citas → abrir la traza.

### Casos de borde

| Escenario | Comportamiento esperado |
|---|---|
| Proceso sin fecha de recepción de ofertas | No se considera abierto; no aparece en emparejamiento |
| Proceso con código de categoría `UNSPECIFIED` | Se empareja solo por texto; la razón "familia de categoría" no se muestra |
| Texto de objeto idéntico en miles de contratos | Se indexa una sola vez; los resultados agrupan los contratos que lo comparten |
| Proveedor con NIT que no cumple la regla de persona jurídica | Se trata como persona natural (sin ficha pública) |
| Representante legal con identificador vacío o de relleno (`0`, `No Definido`) | No genera aristas |
| Contrato cuyo proceso no se encuentra | Se conserva el contrato; la arista con el proceso queda ausente y se cuenta en el informe de ingesta |
| Texto de un contrato que contiene instrucciones dirigidas a un modelo de lenguaje | Se trata como dato; no altera las herramientas disponibles ni sus límites |
| La fuente no responde durante la actualización | Reintentos con espera creciente; si persiste, la actualización se marca fallida y se sirven los datos anteriores con su fecha |
| El servicio del modelo de lenguaje no responde | La búsqueda léxica sigue; las funciones afectadas responden "no disponible temporalmente" |
| Pregunta estructurada que devolvería más de 200 filas | Se devuelven 200 y se indica que el resultado está truncado |

## Technical Considerations

Solo restricciones; el diseño está en [architecture.md](architecture.md).

- **Presupuesto:** cercano a cero. La demo debe funcionar en capas gratuitas y tener un tope de gasto que, al alcanzarse, desactive funciones en lugar de facturar.
- **Tiempo:** una persona, 8-10 horas por semana.
- **Datos:** licencia CC BY-SA 4.0 y términos del portal ([data-sources.md §6](data-sources.md)). Los datos redistribuidos heredan la licencia; el código es MIT.
- **Datos personales:** el corpus contiene datos de personas naturales. La Ley 1581 de 2012 exceptúa de autorización los datos de naturaleza pública, pero mantiene el resto de deberes para quien los trate **[S]** ([art. 10](https://leyonline.co/laws/ley-1581-de-2012/articulo-10-casos-en-que), consultado en una réplica no oficial). La política de Colombia Compra Eficiente indica que cada entidad contratante es la responsable de los datos personales que publica y que las solicitudes sobre esos datos se dirigen primero a ella **[V]** 2026-11-19, [política de tratamiento](https://operaciones.colombiacompra.gov.co/transparencia/politica-de-tratamiento-de-datos-personales). Nada de esto es asesoría legal; ver Q-1.
- **Integraciones:** portal de datos abiertos (lectura), un proveedor de modelos de lenguaje y de embeddings, clientes compatibles con Model Context Protocol.
- **Volumen:** 5,7 millones de contratos y 9,1 millones de filas de procesos hoy **[V]**; unas 20.000 filas nuevas de procesos por semana **[V]**.
- **Idioma:** los datos y la interfaz están en español; el repositorio se presenta en inglés.
- **Reproducibilidad:** todo número publicado debe poder regenerarse desde el repositorio.

## Monetización (hipótesis)

Ninguna de estas hipótesis está validada; no se encontraron datos de disposición a pagar. Se documentan porque condicionan qué se mide.

| Línea | Hipótesis | Referencia de precio | Qué la validaría |
|---|---|---|---|
| Alertas para pymes por suscripción | Una pyme paga por recibir menos procesos y más pertinentes que con filtros por código | El País Licita: 60.800 COP/mes (Alertas) y 160.000 COP/mes (Pro), anual antes de IVA **[V]**. SECOP II ofrece notificaciones propias sin costo **[S]** ([guía de suscripción a notificaciones](https://operaciones.colombiacompra.gov.co/secop-ii/3247/23694/Suscripci%C3%B3n%20a%20notificaciones)). Open Opportunities monitorea SECOP a diario y envía oportunidades por correo; su precio no figura en la página consultada **[V]** [openopps.com](https://openopps.com/sources/colombia-secop/) | SM-7, más cinco conversaciones con pymes que comparen las coincidencias con lo que usan hoy |
| Búsquedas de debida diligencia para periodistas y cumplimiento | Un equipo de cumplimiento paga por informe o por puesto para perfilar proveedores con evidencia enlazada | Sin referencia encontrada | Tres usuarios de ese perfil que completen una investigación real y digan qué les faltó |

Diferenciador pretendido frente a lo existente: publicar la calidad medida de las coincidencias y mostrar la razón de cada una. La ventaja es débil si un competidor con más datos (pliegos, planes de compra) empareja mejor; por eso SM-1 se mide contra la línea base que una pyme puede hacer hoy gratis.

Cobro: fuera de alcance. Stripe no lista a Colombia entre los países donde opera **[S]** ([stripe.com/global](https://stripe.com/global)); las pasarelas locales no se evaluaron.

## Dependencies & Risks

| Dependencia | Responsable | Estado | Impacto si falla |
|---|---|---|---|
| API de datos abiertos de datos.gov.co | Colombia Compra Eficiente / MinTIC | Operativa el 2026-11-19 **[V]** | Sin datos frescos; el histórico ya incorporado sigue sirviendo |
| Token de aplicación de la API | Autor | Por solicitar (T-003) | Ingesta más lenta y sujeta a límite por IP |
| Capas gratuitas de alojamiento, base de datos y modelos | Proveedores | Verificadas en parte; ver [architecture.md](architecture.md#stack) | Demo caída; la ejecución local no se ve afectada |
| Modelo de embeddings alojado equivalente al local | Proveedor | Por verificar (T-010) | Hay que generar todos los embeddings por la API de pago |

Riesgos sembrados por el pre-mortem ("es mayo de 2027 y el proyecto fracasó; ¿por qué?"):

| # | Modo de fallo | Prob. | Impacto | Señal temprana | Mitigación | Responsable |
|---|---|---|---|---|---|---|
| R-1 | El etiquetado nunca termina y no hay tabla de resultados | Alta | Fatal | Menos de la mitad de las etiquetas de un conjunto a mitad de su ciclo | Tope de 12 h por conjunto; se reduce el número de consultas antes que el protocolo; herramienta de etiquetado con teclado construida antes de etiquetar | Autor |
| R-2 | Demasiado alcance para 8-10 h semanales; nada queda terminado | Alta | Alto | Un ciclo cierra sin su entregable publicable | Ciclos con corte duro; orden de recorte escrito; cada ciclo publica algo completo | Autor |
| R-3 | La fuente cambia (nuevo SECOP, esquema, conjunto reemplazado) | Media | Alto | La actualización diaria falla por esquema o volumen (FR-5) | Identificadores de conjunto en configuración; instantáneas crudas locales; detector de esquema | Autor |
| R-4 | Reclamo por datos personales o por una señal leída como acusación | Media | Alto | Un mensaje por el canal de contacto | Lista permitida, exclusión de personas naturales, redacción neutra, canal y procedimiento de retiro (FR-27) | Autor |
| R-5 | Una capa gratuita cambia de condiciones y la demo muere o factura | Media | Medio | Aviso del proveedor; error 402/429 sostenido | Proveedores detrás de interfaces; tope de gasto; ejecución local como camino principal; revisión mensual | Autor |
| R-6 | El emparejamiento semántico no supera al filtro por código | Media | Medio | En desarrollo, la variante combinada queda a menos de 3 puntos de la línea base | Se publica el resultado negativo con análisis de fallos; el proyecto no depende de ganar, depende de medir | Autor |
| R-7 | Los vectores binarios pierden demasiado recall en textos cortos | Media | Alto | SM-2 por debajo de 0,95 en T-012 | Se decide en M1, antes de construir sobre ello; alternativas ya definidas en ADR-0003 | Autor |

## Timeline & Milestones

| Hito | Descripción | Fecha objetivo |
|---|---|---|
| Ciclo 1 | Esqueleto desplegado, prueba de escala y cuantización, privacidad e ingesta completas | 2027-01-03 |
| Ciclo 2 | Emparejamiento medido contra la línea base; contratos similares sobre el corpus completo | 2027-02-14 |
| Ciclo 3 | Grafo y señales; consultas estructuradas medidas | 2027-03-28 |
| Ciclo 4 | Agente investigador medido; servidor de herramientas; análisis de fallos publicado | 2027-05-09 |

## Open Questions

Lista viva en [open-questions.md](open-questions.md). Ninguna bloquea el inicio: cada una tiene un supuesto de trabajo.

## Clarifications

### Sesión 2026-11-19

Preguntas resueltas por decisión del autor al cerrar la especificación:

- Q: ¿La instancia pública debe permitir buscar contratistas persona natural? → A: No. Se excluyen por nombre e identificador; solo cuentan en agregados (FR-3, FR-14).
- Q: ¿Hace falta una cuenta para guardar un perfil? → A: No. Enlace secreto sin datos personales (FR-10).
- Q: ¿Cómo se entregan las alertas en v1? → A: Feed suscribible; correo queda en futuro (FR-12).
- Q: ¿Qué significa "proceso abierto"? → A: Fecha de recepción de ofertas posterior al momento de la consulta (glosario).
- Q: ¿Qué línea base representa lo que una pyme hace hoy? → A: Filtro por código de categoría más palabra clave (SM-1).

## Glosario

| Término | Significado en este sistema | Nombre en el código | No confundir con |
|---|---|---|---|
| Proceso | Procedimiento de contratación publicado por una entidad en SECOP II | `Tender` | Contrato |
| Proceso abierto | Proceso cuya fecha de recepción de ofertas es posterior al momento de la consulta | `OpenTender` | El campo "estado de apertura" de la fuente, que no se usa |
| Contrato | Contrato electrónico firmado, resultado o no de un proceso competitivo | `Contract` | Proceso |
| Entidad | Organismo público que compra | `Buyer` | Proveedor |
| Proveedor | Persona jurídica o natural que oferta o contrata | `Supplier` | Entidad |
| Persona jurídica | Proveedor cuyo documento es un NIT de 9 dígitos que empieza por 8 o 9 | `Supplier.Kind = legal` | Persona natural con NIT |
| Representante legal | Persona registrada como representante de un proveedor persona jurídica | `LegalRep` | Ordenador del gasto, supervisor |
| Oferente | Proveedor que presentó propuesta en un proceso | `Bidder` | Adjudicatario |
| Único oferente | Proceso de modalidad competitiva adjudicado habiendo recibido una sola oferta | `single_bidder` | Contratación directa |
| Perfil | Descripción de una empresa usada para emparejar | `Profile` | Cuenta de usuario (no existe) |
| Coincidencia | Proceso abierto ordenado para un perfil, con sus razones | `Match` | Resultado de búsqueda libre |
| Alerta | Coincidencia nueva registrada tras una actualización diaria | `Alert` | Notificación por correo (no existe) |
| Señal | Hecho calculado sobre los datos, con definición y evidencia | `Signal` | Acusación, puntaje de riesgo |
| Investigación | Pregunta de varios pasos resuelta con herramientas, con citas y traza | `Investigation` | Consulta estructurada |
| Consulta estructurada | Pregunta en lenguaje natural traducida a una consulta de solo lectura | `SQLQuery` | Investigación |
| Variante | Configuración de recuperación que puede medirse por separado | `Variant` | Modelo |
| Conjunto etiquetado | Consultas con juicios de relevancia o respuestas de referencia, con protocolo y particiones | `dataset` | Corpus |
| Instancia pública | La demo desplegada, con una porción de los datos y tope de gasto | `demo` | Laboratorio |
| Laboratorio | Ejecución local con el corpus completo, donde se mide | `lab` | Instancia pública |
| Actualización diaria | Incorporación de los registros nuevos o modificados de la fuente | `ingest run` | Reconstrucción completa |

## Índice de supuestos

| ID | Supuesto | Qué lo falsaría | Dónde se comprueba |
|---|---|---|---|
| A-1 | Las pymes proveedoras pierden oportunidades por la dificultad de encontrarlas | Cinco pymes que digan que el filtro por código les basta | Conversaciones tras el ciclo 2 |
| A-2 | El autor dispone de una máquina con GPU capaz de generar embeddings de millones de textos cortos en horas | Menos de 200 textos por segundo en T-010 | T-010 |
| A-3 | El modelo de embeddings alojado por el proveedor produce vectores equivalentes a los de sus pesos abiertos | Similitud coseno media inferior a 0,99 en 200 textos | T-010 |
| A-4 | La capa gratuita del alojamiento de contenedores elegido admite un servicio que escala a cero sin costo | La página de precios lo contradice o exige pago mínimo | T-008 |
| A-5 | La API admite páginas de 50.000 filas | Error o truncamiento al pedir ese tamaño | T-009 |
| A-6 | Extraer 5,7 millones de filas por la API toma menos de 8 horas | Menos de 200 filas por segundo sostenidas | T-009 |
| A-7 | `contratos.proceso_de_compra` se une con `procesos.id_del_portafolio` | Cobertura de la unión inferior al 90 % | T-014 |
| A-8 | Un NIT de 9 dígitos que empieza por 8 o 9 identifica a una persona jurídica | Más del 2 % de errores en una muestra de 200 revisada a mano | T-013 |
| A-9 | La porción de la instancia pública cabe en 1 GB de base de datos | Tamaño medido superior a 900 MB con 24 meses de datos | T-015 |
| A-10 | Título y descripción del proceso bastan para emparejar sin leer los pliegos | Más de un tercio de los fallos del análisis se debe a información que solo está en los pliegos | T-040 |
| A-11 | Tratar datos de naturaleza pública con las salvaguardas de ADR-0004 es suficiente para una demo no comercial | Concepto jurídico o respuesta de la autoridad en sentido contrario | Q-1 |
| A-12 | Las versiones estables de las bibliotecas elegidas soportan lo que el diseño les pide | La documentación oficial lo contradice al fijar versiones | T-001, T-011, T-038 |
| A-13 | Un modelo de lenguaje de bajo costo con llamadas a herramientas alcanza los objetivos SM-3 y SM-4 | Ninguno de los tres candidatos supera el 60 % en desarrollo | T-034, T-037 |

## Apéndice

- Documentos relacionados: [architecture.md](architecture.md), [evaluation-plan.md](evaluation-plan.md), [security-baseline.md](security-baseline.md), [plan/tasks.md](plan/tasks.md).
- Historial: 0.1.0 (2026-11-19) versión inicial.
