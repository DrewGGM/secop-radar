// Package ingest brings SECOP datasets into the catalog. It is the only place
// that sees source column names, and it applies the privacy rules of ADR-0004
// before anything is written to disk or to the database.
package ingest

import "slices"

// Dataset names one SECOP II dataset; the value is also the key of
// platform.Config.Datasets and the directory name under RADAR_RAW_DIR.
type Dataset string

// The four SECOP II datasets of docs/data-sources.md §1.
const (
	DatasetTenders   Dataset = "tenders"
	DatasetContracts Dataset = "contracts"
	DatasetBids      Dataset = "bids"
	DatasetSuppliers Dataset = "suppliers"
)

// allowlists are the columns of docs/data-sources.md §4. A starred column
// (supplier documents, names and legal representatives) joins a list only
// together with the transformation that protects it (supplierColumns), so it
// cannot reach the system before that code exists: the tenders and
// contracts lists are complete, the other datasets get theirs in T-028.
// Changing a list requires changing ADR-0004.
var allowlists = map[Dataset][]string{
	DatasetContracts: {
		"id_contrato", "referencia_del_contrato", "proceso_de_compra", "estado_contrato",
		"nombre_entidad", "nit_entidad", "codigo_entidad", "departamento", "ciudad", "orden",
		"sector", "codigo_de_categoria_principal", "descripcion_del_proceso",
		"objeto_del_contrato", "tipo_de_contrato", "modalidad_de_contratacion",
		"justificacion_modalidad_de", "fecha_de_firma", "fecha_de_inicio_del_contrato",
		"fecha_de_fin_del_contrato", "duraci_n_del_contrato", "dias_adicionados",
		"valor_del_contrato", "origen_de_los_recursos", "destino_gasto", "es_grupo", "es_pyme",
		"urlproceso", "ultima_actualizacion", "codigo_proveedor", "tipodocproveedor",
		"documento_proveedor", "proveedor_adjudicado", "nombre_representante_legal",
		"identificaci_n_representante_legal",
	},
	DatasetTenders: {
		"id_del_proceso", "referencia_del_proceso", "id_del_portafolio", "entidad",
		"nit_entidad", "codigo_entidad", "departamento_entidad", "ciudad_entidad",
		"ordenentidad", "nombre_del_procedimiento", "descripci_n_del_procedimiento", "fase",
		"estado_del_procedimiento", "estado_resumen", "modalidad_de_contratacion",
		"precio_base", "duracion", "unidad_de_duracion", "fecha_de_publicacion_del",
		"fecha_de_ultima_publicaci", "fecha_de_recepcion_de", "fecha_de_apertura_de_respuesta",
		"proveedores_invitados", "respuestas_al_procedimiento", "proveedores_unicos_con",
		"numero_de_lotes", "adjudicado", "id_adjudicacion", "fecha_adjudicacion",
		"valor_total_adjudicacion", "codigo_principal_de_categoria", "categorias_adicionales",
		"tipo_de_contrato", "subtipo_de_contrato", "urlproceso", "codigoproveedor",
		"nit_del_proveedor_adjudicado", "nombre_del_proveedor",
	},
	DatasetBids: {
		"id_procedimiento", "fecha_publicaci_n", "nit_entidad", "codigo_entidad", "codigo_proveedor",
	},
	DatasetSuppliers: {
		"codigo", "es_entidad", "es_grupo", "esta_activa", "fecha_creacion",
		"codigo_categoria_principal", "descripcion_categoria_principal", "departamento",
		"municipio", "tipo_empresa", "espyme",
	},
}

// Allowlist returns the only columns of d that may be requested from the
// source, or nil for an unknown dataset. The result is a copy, so a caller
// cannot widen the list for everyone else.
func Allowlist(d Dataset) []string {
	return slices.Clone(allowlists[d])
}
