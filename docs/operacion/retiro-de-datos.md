# Procedimiento de corrección y retiro de información (FR-27)

Aplica a la instancia pública, al repositorio y a las instantáneas publicadas. La instancia pública enlaza este procedimiento desde el pie de cada ficha y desde la página de estado.

## Canal

Un buzón de correo dedicado al proyecto (Q-7 en [open-questions.md](../open-questions.md)). No se piden datos distintos de los necesarios para ubicar el registro: el enlace a la ficha o el identificador del contrato o proceso, y qué se solicita.

## Tipos de solicitud y plazos

Plazos tomados de los artículos 14 y 15 de la Ley 1581 de 2012 **[S]** (ver [security-baseline.md §5.3](../security-baseline.md)).

| Tipo | Ejemplo | Plazo de respuesta | Prórroga máxima |
|---|---|---|---|
| Consulta | "¿Qué datos míos muestra la demo?" | 10 días hábiles desde la recepción | 5 días hábiles, avisando el motivo antes de vencer el primer plazo |
| Reclamo de corrección | "El nombre del representante está mal escrito" | 15 días hábiles | 8 días hábiles, avisando el motivo |
| Reclamo de supresión | "Retiren mi nombre de la ficha de la empresa X" | 15 días hábiles | 8 días hábiles, avisando el motivo |

## Pasos

1. **Registrar** la solicitud en `docs/operacion/solicitudes.md` (fecha, tipo, registro afectado; sin copiar datos personales del solicitante más allá del correo de respuesta, que se borra al cerrar).
2. **Ubicar** el registro en la base de la instancia pública y del laboratorio.
3. **Decidir:**
   - Si el dato está mal en la fuente: se informa que la corrección corresponde a la entidad que lo publicó (política de Colombia Compra Eficiente, PRD) y se ofrece ocultarlo mientras tanto.
   - Si es un nombre de representante legal o un texto con un dato personal: se suprime.
4. **Suprimir:** `radar suppress add --kind <legal_rep|contract|tender> --id <id> --reason <texto>` añade la fila a `suppression`; la ingesta deja de cargar ese dato y `radar suppress apply` lo borra de las tablas, de los archivos crudos del laboratorio y de los derivados. Si el dato está en una instantánea publicada, se retira el recurso del lanzamiento y se publica una nueva versión sin él.
5. **Responder** dentro del plazo con lo que se hizo.
6. **Cerrar** la entrada del registro y borrar el correo de respuesta.

## Qué no hace el proyecto

- No suprime datos de la fuente oficial ni puede hacerlo.
- No entrega datos a terceros que los soliciten sobre otra persona.
