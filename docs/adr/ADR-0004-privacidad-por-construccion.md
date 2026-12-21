# ADR-0004: Privacidad por construcción — lista permitida, seudonimización en tránsito y exclusión de personas naturales

## Estado
Aceptada — 2026-11-19

## Reversibilidad
- **Tipo de puerta:** de un solo sentido. Un número de documento escrito en claro en un archivo crudo, en un registro o en un respaldo no se puede "des-escribir"; y cambiar la clave de seudonimización obliga a reconstruir todo lo derivado.
- **Costo de revertir:** relajar la política es barato en código y caro en riesgo (R-4). Endurecerla después de publicar exige purgar archivos crudos, respaldos y datos redistribuidos: no se puede garantizar.
- **Señal para revisarla:** un concepto jurídico o una respuesta de la autoridad sobre Q-1 (A-11), o un reclamo por el canal de FR-27.

## Contexto
El 84,4 % de los contratos son con personas naturales identificadas por cédula **[V]** ([data-sources.md §2](../data-sources.md)). Los conjuntos traen datos bancarios, domicilios, teléfonos, correos y datos de ordenadores del gasto y supervisores ([data-sources.md §3](../data-sources.md)). La Ley 1581 de 2012 exceptúa de autorización los datos de naturaleza pública, pero mantiene los demás deberes del responsable del tratamiento **[S]**. La política de Colombia Compra Eficiente remite las solicitudes sobre datos personales a la entidad que los publicó **[V]**. El grafo de proveedores necesita a los representantes legales para la arista "comparten representante" (FR-15).

## Factores de decisión
* **Imprescindible:** ningún número de identificación de persona natural ni de representante legal en claro en ningún almacenamiento (FR-3), comprobado por prueba.
* **Imprescindible:** que una columna nueva de la fuente no entre sin una decisión explícita (FR-2).
* **Imprescindible:** que la instancia pública no permita encontrar a una persona natural.
* **Deseable:** conservar la arista "comparten representante" sin exponer el documento del representante.

## Decisión
1. **Lista permitida.** La ingesta construye `$select` solo con las columnas de [data-sources.md §4](../data-sources.md). Cambiar una lista exige modificar este ADR.
2. **Clasificación con denegación por defecto.** Un proveedor es persona jurídica solo si su documento es de tipo NIT y, tras quitar puntos, espacios, guiones y dígito de verificación, tiene 9 dígitos y empieza por 8 o 9 **[A]** (A-8). Todo lo demás, incluido el dato ausente o el tipo desconocido, es persona natural.
3. **Transformación antes de la primera escritura (AD-3).** La función que recibe la página de la API:
   - Persona natural: `doc_key = HMAC-SHA256(clave, "nat" ‖ "" ‖ número_normalizado)` en hexadecimal, con las partes separadas por un byte nulo; nombre descartado. El tipo de documento va siempre vacío, aunque la fuente lo traiga: los procesos no lo tienen (su columna `nit_del_proveedor_adjudicado` lleva la cédula cuando gana una persona natural), y con el tipo la misma persona tendría un seudónimo distinto en cada conjunto, de modo que una solicitud de retiro (FR-27) y la lista de supresión no encontrarían todas sus filas. Consecuencia aceptada: dos documentos de tipos distintos con el mismo número (una cédula y una cédula de extranjería) comparten seudónimo. El tipo sí decide la clasificación (punto 2) donde la fuente lo trae.
   - Persona jurídica: NIT en claro (identifica a una empresa).
   - Representante legal, solo de personas jurídicas: nombre en claro; `rep_id = HMAC-SHA256(clave, "rep" ‖ "" ‖ número_normalizado)`, con los mismos separadores nulos. Se usa la etiqueta fija `"rep"` porque el tipo de documento del representante está en la lista prohibida; consecuencia buscada: el `rep_id` de una persona no coincide con su `doc_key` cuando además contrata como persona natural.
   - Representante con identificador vacío o de relleno (`0`, `No Definido`, menos de 5 dígitos): se descarta y no genera aristas.
   - Texto libre (`objeto_del_contrato`, `descripcion_del_proceso`, `descripci_n_del_procedimiento`, `nombre_del_procedimiento`): `ScrubText` sustituye secuencias de 6 a 11 dígitos precedidas de "C.C.", "CC", "cédula", "NIT", "documento" o "identificación" por `[DOC]`.
   - Los archivos crudos guardan la página ya transformada.
4. **Clave.** `RADAR_PSEUDONYM_KEY`, 32 bytes aleatorios, solo en variables de entorno o secretos del pipeline; nunca en el repositorio, en registros ni en la instancia de servicio (el subcomando `serve` no la necesita y no la carga). `radar ingest --from-raw` tampoco la exige: los archivos crudos ya guardan el NIT o el seudónimo, y lo que no tenga una de esas dos formas se descarta ([open-questions.md](../open-questions.md) Q-41). Rotarla significa reconstruir la base desde la API, no desde los archivos crudos.
5. **Instancia pública.** Solo contratos con persona jurídica; los procesos y ofertas conservan a las personas naturales seudonimizadas y sin nombre. No existe endpoint, herramienta ni vista que busque o liste representantes legales por nombre; el nombre solo aparece dentro de la ficha de un proveedor persona jurídica (FR-14).
6. **Fuera del servicio.**
   - Al modelo de lenguaje no se le envían nombres de representantes: las herramientas devuelven `rep:<8 primeros hex del rep_id>` y la interfaz sustituye el nombre al mostrar.
   - Las vistas de `qa` (ADR-0005) no exponen `legal_rep.name`.
   - Las instantáneas de evaluación publicadas (ADR-0007) reemplazan `legal_rep.name` por el mismo token.
   - Los conjuntos etiquetados solo citan contratos con persona jurídica.
7. **Retención y retiro.** Trazas y registros de consulta, 90 días; perfiles sin acceso en 180 días. Una solicitud de retiro por el canal de FR-27 añade el identificador a `suppression` (lista de supresión que la ingesta aplica en cada actualización) y se responde en los plazos de [docs/operacion/retiro-de-datos.md](../operacion/retiro-de-datos.md).

## Consecuencias
### Positivas
- El caso más común (cédula de contratista) nunca deja rastro en claro, tampoco en archivos que nadie revisa.
- La arista de representante compartido se mantiene con un identificador estable.
### Negativas
- Sin la clave no se puede volver a unir un proveedor natural con su cédula: correcciones puntuales piden reconstruir.
- Los nombres de personas que aparezcan dentro del texto libre no se detectan; es un riesgo residual aceptado (RA-1 en [security-baseline.md](../security-baseline.md)).
### Riesgos
- Un HMAC de un espacio pequeño (cédulas de hasta 10 dígitos) se invierte por fuerza bruta si la clave se filtra. Mitigación: la clave no vive en el contenedor que sirve tráfico.
- A-8 falla y personas naturales con NIT de 9 dígitos que empieza por 8 o 9 quedan como jurídicas. Se mide en T-013 con 200 casos revisados a mano.
### Puntos de sensibilidad
- `ingest.ClassifySupplier`, `ingest.Pseudonymize`, `ingest.ScrubText`: criticidad alta, pruebas de propiedad y de mutación.
### Puntos de compromiso
- Riqueza del grafo y de las respuestas frente a exposición de personas (SM-C2).

## Alternativas consideradas
1. **Guardar todo y filtrar al mostrar** — rechazada: deja datos en claro en la base, en archivos crudos y en respaldos; un error de una consulta los expone.
2. **Descartar a los representantes legales por completo** — elimina la arista más útil de FR-15 y la señal de representante compartido de FR-16.
3. **Hash sin clave (SHA-256)** — invertible por diccionario en minutos sobre el espacio de cédulas.
4. **Cifrado reversible del documento** — permitiría correcciones, pero convierte la base en un almacén de documentos en claro para quien tenga la clave; no compra nada que el proyecto necesite.

## Notas de implementación
- Pruebas de aptitud: `go test ./internal/ingest/ -run 'TestAllowlist|TestSentinel|TestClassify'` y `go test -tags integration ./internal/catalog/ -run TestPrivacyInvariants`.
- La prueba centinela inyecta un documento conocido (`1012345678`) en una página simulada y busca su valor en claro en la base, en `RADAR_RAW_DIR` y en la salida de registros capturada; debe haber cero apariciones.
