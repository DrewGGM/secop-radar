# secop-radar — Índice del diseño

Estado: listo para implementar · Última actualización: 2026-11-20

Este archivo es un índice. Cada sección resume en un párrafo y enlaza al documento que tiene el contenido.

## 1. Problema y usuarios → [prd.md](prd.md#overview)
La contratación pública colombiana es abierta pero no es encontrable: una pyme tiene que revisar unas 20.000 filas nuevas de procesos por semana con filtros por código, y un periodista tiene que descargar millones de filas para cruzar proveedores, representantes y entidades. secop-radar empareja empresas con procesos abiertos e investiga redes de proveedores sobre los datos abiertos de SECOP II, con todo lo que afirma medido.

## 2. Especificación → [prd.md](prd.md)
Objetivo principal: una tabla de resultados creíble (conjunto etiquetado, línea base, ablación, costo y latencia por consulta). Métrica titular: nDCG@10 del emparejamiento frente al filtro por código y palabra clave (SM-1). Límite duro: no se perfilan personas naturales; no es un detector de fraude; no hay cuentas, pagos ni correo. 27 requisitos (FR-1 a FR-27), 9 historias, 13 supuestos con su prueba.

## 3. Fuentes de datos → [data-sources.md](data-sources.md)
Cuatro conjuntos de SECOP II en datos.gov.co, lista de columnas permitidas, columnas sensibles y condiciones de uso (CC BY-SA 4.0).

## 4. Arquitectura → [architecture.md](architecture.md) · decisiones → [adr/README.md](adr/README.md)
Monolito modular en Go sobre PostgreSQL con pgvector; evaluación en Python como programa aparte que mide por la API. Característica rectora: evaluabilidad. Dos despliegues del mismo código: laboratorio con el corpus completo e instancia pública con una porción en capas gratuitas. Siete ADR cubren las puertas de un solo sentido: lenguaje y estilo, base de datos, embeddings y cuantización, privacidad, consulta estructurada, grafo y agente, y evaluación con instantáneas. La sección 12 de la arquitectura lista lo que deliberadamente no se construye.

## 5. Seguridad y privacidad → [security-baseline.md](security-baseline.md)
OWASP ASVS 5.0 nivel 2. Diagrama de flujo de datos con siete límites de confianza, 40 amenazas STRIDE con disposición y prueba, 12 casos de abuso, tratamiento de datos personales bajo la Ley 1581, inyección de instrucciones desde el texto de los contratos y topes de gasto. Procedimiento de retiro en [operacion/retiro-de-datos.md](operacion/retiro-de-datos.md).

## 6. Calidad y operación → [quality-baseline.md](quality-baseline.md)
Reglas de código por lenguaje, una o más funciones de aptitud por característica, puertas de CI como comandos, cuatro SLO con política de presupuesto de error, observabilidad, guías de operación y registro de deuda técnica.

## 7. Pruebas → [testing-strategy.md](testing-strategy.md)
Tipos de prueba por componente, cobertura por criticidad (90 % y mutación en privacidad, tope de gasto y guarda de consultas), TDD obligatorio en esos núcleos y los cuatro niveles de validación como comandos literales.

## 8. Evaluación → [evaluation-plan.md](evaluation-plan.md)
Cuatro conjuntos (`match`, `recall`, `sql`, `investigation`), protocolo de etiquetado con tope de 12 h, métricas con intervalos de confianza, líneas base, tabla de ablación, costo y latencia por consulta, y disciplina de la partición de prueba (máximo 3 ejecuciones).

## 9. Plan → [plan/README.md](plan/README.md) · tareas → [plan/tasks.md](plan/tasks.md)
M0 esqueleto desplegado (búsqueda léxica de punta a punta en la URL pública), M1 riesgo principal (escala y cuantización medidas), M2 privacidad e ingesta, y después las historias como rebanadas verticales hasta la publicación en mayo de 2027. 43 tareas con siete campos y comando de verificación, definición de terminado y comprobación de consistencia.

## 10. Riesgos y deuda
Riesgos del pre-mortem en [prd.md](prd.md#dependencies--risks) (R-1 a R-7); riesgos aceptados en [security-baseline.md §6](security-baseline.md); deuda técnica en [quality-baseline.md §9](quality-baseline.md).

## 11. Preguntas abiertas → [open-questions.md](open-questions.md)

## 12. Glosario → [prd.md](prd.md#glosario)

## 13. Operación → [operacion/](operacion/retiro-de-datos.md)
Procedimiento de retiro, registro de solicitudes y registro de incidentes.
