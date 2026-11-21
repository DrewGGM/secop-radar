#!/usr/bin/env bash
# Probe of the public instance (docs/quality-baseline.md §4), run every six
# hours by .github/workflows/probe.yml: one search that must return results,
# and GET /v1/meta with the freshness of the tenders (SLO-3) once the service
# has it. It prints the search latency (SLO-2) and its X-Request-Id, the key
# to find the request in the platform logs.
# Usage: scripts/probe.sh <base-url> [query]. Needs curl, jq and GNU date.
# PROBE_MAX_AGE_HOURS (default 36) and PROBE_SLOW_SECONDS (default 1.5) move
# the freshness limit and the latency above which it warns. Any failure exits
# non-zero.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || -z "$1" ]]; then
  echo "uso: scripts/probe.sh <url> [consulta]" >&2
  exit 2
fi
base="${1%/}"
query="${2:-mantenimiento}"
max_age_hours="${PROBE_MAX_AGE_HOURS:-36}"
slow_seconds="${PROBE_SLOW_SECONDS:-1.5}"
[[ "$max_age_hours" =~ ^[0-9]+$ ]] || {
  echo "probe: PROBE_MAX_AGE_HOURS debe ser un entero de horas" >&2
  exit 2
}
[[ "$slow_seconds" =~ ^[0-9]+(\.[0-9]+)?$ ]] || {
  echo "probe: PROBE_SLOW_SECONDS debe ser un número de segundos" >&2
  exit 2
}

fail() {
  echo "probe: FALLO: $*" >&2
  exit 1
}

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# The first request after a suspension pays the cold start of the container
# and of Neon, which the latency SLI excludes; /readyz takes that hit, with
# room for it, so the timed search below measures a warm service.
curl --silent --show-error --fail --max-time 60 \
  --retry 5 --retry-delay 3 --retry-connrefused "$base/readyz" >/dev/null ||
  fail "GET /readyz no respondió 2xx"
echo "probe: ok /readyz"

code="$(curl --silent --show-error --max-time 15 -G "$base/v1/tenders" --data-urlencode "q=$query" \
  --dump-header "$work/search.headers" --output "$work/search.json" \
  --write-out '%{http_code} %{time_total}')" || fail "GET /v1/tenders?q=$query no respondió"
read -r status seconds <<<"$code"
request_id="$(awk 'tolower($1) == "x-request-id:" { sub(/\r$/, "", $2); print $2 }' "$work/search.headers")"
[[ "$status" == 200 ]] || fail "GET /v1/tenders?q=$query respondió $status (request_id ${request_id:-ninguno})"
count="$(jq -e '.results | length' "$work/search.json")" || fail "la búsqueda no devolvió una lista results"
[[ "$count" -gt 0 ]] || fail "la búsqueda de \"$query\" no devolvió resultados"
jq -e '.source.attribution == "Fuente: Portal de Datos Abiertos www.datos.gov.co"
  and .source.license == "CC BY-SA 4.0"' "$work/search.json" >/dev/null ||
  fail "la búsqueda no trae source con atribución y licencia"
echo "probe: ok /v1/tenders?q=$query ($count resultados, ${seconds} s, request_id ${request_id:-ninguno})"
if awk -v s="$seconds" -v max="$slow_seconds" 'BEGIN { exit !(s > max) }'; then
  echo "probe: AVISO: la búsqueda tardó ${seconds} s, más que el objetivo de ${slow_seconds} s (SLO-2)" >&2
fi

# SLO-3 is about the daily update: its clock is the end of the last
# successful run, which only GET /v1/meta reports (T-016). source.updated_at
# of the search is the newest publication date of the source, and on
# 2026-11-21 that field already lagged 45 hours behind the dataset itself
# (docs/measurements/T-008-alojamiento.md), so it is shown but not judged.
meta_status="$(curl --silent --show-error --max-time 15 --output "$work/meta.json" \
  --write-out '%{http_code}' "$base/v1/meta")" || fail "GET /v1/meta no respondió"
if [[ "$meta_status" == 404 ]]; then
  echo "probe: /v1/meta no existe todavía; la frescura no se comprueba (source.updated_at $(jq -r '.source.updated_at' "$work/search.json"))"
  exit 0
fi
[[ "$meta_status" == 200 ]] || fail "GET /v1/meta respondió $meta_status"
jq -e '.datasets | type == "array"' "$work/meta.json" >/dev/null ||
  fail "GET /v1/meta no trae una lista datasets"
tenders="$(jq -c 'first(.datasets[] | select(.name == "tenders")) // empty' "$work/meta.json")"
[[ -n "$tenders" ]] || fail "GET /v1/meta no trae el conjunto tenders"
last_run="$(jq -r '.status // ""' <<<"$tenders")"
if [[ "$last_run" == failed ]]; then
  fail "la última actualización de tenders falló: $(jq -r '.failure_reason // "sin motivo"' <<<"$tenders")"
fi
echo "probe: ok /v1/meta (tenders: ${last_run:-sin estado})"

# The service writes RFC 3339 in UTC; fractional seconds, if a later version
# adds them, are dropped because jq only parses whole seconds.
updated_at="$(jq -r '.updated_at // ""' <<<"$tenders")"
updated_epoch="$(jq -rn --arg t "$updated_at" '$t | sub("\\.[0-9]+Z$"; "Z") | fromdateiso8601' 2>/dev/null)" ||
  fail "la fecha de actualización \"$updated_at\" no es RFC 3339 en UTC"
age_seconds=$(($(date -u +%s) - updated_epoch))
age_hours="$(awk -v s="$age_seconds" 'BEGIN { printf "%.1f", s / 3600 }')"
((age_seconds < max_age_hours * 3600)) ||
  fail "la última actualización exitosa fue hace ${age_hours} h (updated_at $updated_at); el límite es ${max_age_hours} h (SLO-3)"
echo "probe: ok frescura (${age_hours} h, updated_at $updated_at)"
