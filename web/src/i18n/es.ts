// Every text the interface shows. There is one language in v1, but no string
// lives in a component.

export const es = {
  appTitle: "secop-radar",
  appTagline: "Procesos abiertos de contratación pública en SECOP II",
  queryLabel: "¿Qué busca?",
  queryPlaceholder: "Por ejemplo: suministro de papelería",
  departmentLabel: "Departamento (opcional)",
  departmentPlaceholder: "Por ejemplo: Antioquia",
  submit: "Buscar",
  searching: "Buscando…",
  noResults: "No hay procesos abiertos que coincidan con la búsqueda.",
  resultsCount: (n: number): string => (n === 1 ? "1 proceso abierto" : `${String(n)} procesos abiertos`),
  degraded: "Una parte de la búsqueda falló; estos resultados pueden estar incompletos.",
  untitled: "Proceso sin título",
  buyer: "Entidad",
  department: "Departamento",
  basePrice: "Valor base",
  bidsDueAt: "Cierre",
  method: "Modalidad",
  missing: "No informado",
  officialLink: "Ver el proceso en SECOP II",
  unexpectedError: "No se pudo completar la búsqueda. Inténtelo de nuevo en unos minutos.",
  attribution: "Fuente: Portal de Datos Abiertos www.datos.gov.co",
  license: "Licencia de los datos",
  updatedAt: "Última actualización",
  noData: "sin datos",
} as const;
