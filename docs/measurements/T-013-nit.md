# T-013 · Clasificación de proveedores por NIT

Fecha: 2026-12-20. Mide A-8 ([prd.md](../prd.md)): un NIT de 9 dígitos que empieza por 8 o 9 identifica a una persona jurídica. Falla con más del 2 % de errores en una muestra de 200 revisada a mano ([ADR-0004](../adr/ADR-0004-privacidad-por-construccion.md), riesgo de la decisión 2).

## Resultado

A-8: verdadero (provisional hasta que el autor confirme la revisión)

Ninguno de los 200 proveedores distintos que la regla clasificó como persona jurídica lleva el nombre de una persona natural: error observado 0 de 200 (0 %). Con cero errores en 200, el intervalo de confianza del 95 % de la tasa real llega hasta el 1,8 % (Clopper-Pearson bilateral, 1 − 0,025^(1/200) **[C]**), por debajo del umbral del 2 %.

## Muestra

`radar ingest classify-sample --n 200` contra la API de datos.gov.co, sin token, el 2026-12-20. Lee del conjunto de procesos (`p6dx-8zbt`) solo `nit_del_proveedor_adjudicado` y `nombre_del_proveedor`, dos columnas de la lista permitida, de los procesos con `adjudicado = 'Si'` y documento distinto de `No Definido`, en el orden del identificador de fila del sistema (`:id`). Descarta los documentos de relleno (menos de 5 dígitos) y los que ya vio, clasifica cada uno con `ingest.ClassifySupplier("NIT", documento)` e imprime en pantalla el nombre de los primeros 200 jurídicos distintos; no escribe nada en disco ni en los registros.

La muestra son los primeros documentos en ese orden, no un sorteo: el `:id` no sigue las fechas ni las entidades, pero el intervalo de arriba supone casos independientes, y eso es un supuesto **[A]**.

| Medida **[V]** | Valor |
|---|---|
| Proveedores adjudicados distintos con documento leídos | 210 |
| Clasificados como persona jurídica | 200 |
| Clasificados como persona natural | 10 |

La columna de procesos no tiene tipo de documento: se llama «NIT del proveedor adjudicado» y la fuente pone en ella la cédula cuando gana una persona natural. Se lee como NIT, así que en procesos decide solo la regla de los 9 dígitos; es el caso que esta muestra mide. En contratos (T-014) el tipo viene en `tipodocproveedor`.

## Revisión manual

Revisión provisional, hecha en la pantalla al ejecutar la tarea el 2026-12-20; revisión pendiente del autor. Cada uno de los 200 nombres se juzgó según si nombra a una persona natural (nombre de pila y apellidos) o a una organización. Los nombres no se copian aquí: no hace falta para la cifra y la revisión se hace sobre la pantalla. La tabla es la de la revisión provisional.

| Juicio | Proveedores |
|---|---|
| Nombre de persona natural (error) | 0 |
| Organización reconocible por su forma o su sector (S.A.S., LTDA, S.A., consorcio, fundación, asociación, cooperativa, cabildo, consejo comunitario, junta de acción comunal, municipio, alcaldía, E.S.E., hospital, universidad, aseguradora) | 190 |
| Sigla, marca o palabra sin forma jurídica en el nombre, que no es un nombre de persona | 10 |

Falta que el autor la confirme: `radar ingest classify-sample --n 200` repite la misma muestra mientras la fuente no cambie, y hasta entonces A-8 es provisional. Límite de la revisión: juzga el nombre, no el registro del NIT ante la DIAN. Una persona natural que contrata con el nombre de un establecimiento de comercio y un NIT de 9 dígitos que empieza por 8 o 9 no se distingue así; las diez siglas, marcas o palabras son el lugar donde podría esconderse ese caso.

## Proveedores en los procesos

Conteos por agregación SoQL sobre los procesos con `fecha_de_publicacion_del` posterior al 2026-06-01, el 2026-12-20 **[V]**:

| Medida | Procesos |
|---|---|
| Adjudicados (`adjudicado = 'Si'`) | 42.320 |
| … con `codigoproveedor` definido | 41.377 (97,8 % **[C]**) |
| … con `nit_del_proveedor_adjudicado` definido | 24.516 (57,9 % **[C]**) |
| No adjudicados con `codigoproveedor` definido | 156.447 |

`supplier.supplier_id` es el código de proveedor de SECOP, que también traen contratos (`codigo_proveedor`), proponentes y el registro de proveedores (`codigo`). En dos procesos adjudicados consultados, el `codigoproveedor` del proceso coincidió con el `codigo_proveedor` de su contrato **[V]**; son dos casos, así que la equivalencia es un supuesto **[A]** que la unión de T-014 pone a prueba. Como los procesos no adjudicados también traen `codigoproveedor`, el proveedor solo se toma de los adjudicados, y solo si tiene código y documento; los demás quedan con `tender.awarded_supplier_id` nulo.

Una ingesta del laboratorio con `--since 2026-12-15` (7.424 procesos) **[V]** dejó 38 adjudicados, 22 de ellos con proveedor enlazado, y 18 proveedores: 17 jurídicos con nombre y 1 natural sin nombre; ningún `doc_key` jurídico fuera de la forma de 9 dígitos.

## Regla de fusión

Un mismo código puede llegar de varias fuentes con clasificaciones distintas. `UpsertSuppliers` aplica la denegación por defecto también entre fuentes: si alguna lo clasifica como persona natural, queda natural, conserva su primer seudónimo y pierde el nombre; una fuente posterior que lo vea jurídico no devuelve ni el NIT ni el nombre. Las restricciones de `0004_supplier.sql` lo repiten en el esquema: un natural no puede tener nombre y su `doc_key` solo puede ser un seudónimo de 64 hexadecimales.

## Seudónimo de las personas naturales

El `doc_key` de una persona natural se calcula siempre con el tipo de documento vacío, `Pseudonymize(clave, "nat", "", número)`: los procesos no traen el tipo, y con él la misma persona tendría un seudónimo distinto en cada conjunto, de modo que una solicitud de retiro (FR-27) no encontraría todas sus filas. [ADR-0004](../adr/ADR-0004-privacidad-por-construccion.md) §3 recoge esa fórmula desde el 2026-12-20, antes de la ingesta completa de T-014, porque cambiarla después obliga a recalcular todos los seudónimos.

El `supplier_id` de una persona natural es su código de SECOP, que el registro de proveedores de SECOP publica junto a su nombre y documento: quien tenga el código puede volver a identificarla en la fuente. La API no lo expone todavía; que no lo muestre para personas naturales queda para las tareas de la ficha y la red de proveedores.
