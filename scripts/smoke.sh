#!/usr/bin/env bash
# Smoke test of a running service: liveness, readiness, one search that must
# return results, and the attribution every data response carries (FR-4).
# Usage: scripts/smoke.sh <base-url> [query]. Needs curl and jq. Any failure
# exits non-zero.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "uso: scripts/smoke.sh <url> [consulta]" >&2
  exit 2
fi
base="${1%/}"
# "mantenimiento" is in the titles of about a hundred open tenders of the
# sample, and of many more in any real slice.
query="${2:-mantenimiento}"

fail() {
  echo "smoke: FALLO: $*" >&2
  exit 1
}

# get prints the body of a 2xx answer. curl retries connection refusals and
# 5xx, which covers a container that is still starting or waking up.
get() {
  curl --silent --show-error --fail --max-time 15 \
    --retry 5 --retry-delay 2 --retry-connrefused "$@"
}

check_status() {
  local path="$1" body
  body="$(get "$base$path")" || fail "GET $path no respondió 2xx"
  jq -e '.status == "ok"' <<<"$body" >/dev/null || fail "GET $path respondió $body"
  echo "smoke: ok $path"
}

check_status /healthz
check_status /readyz

body="$(get -G "$base/v1/tenders" --data-urlencode "q=$query")" ||
  fail "GET /v1/tenders?q=$query no respondió 2xx"
count="$(jq -e '.results | length' <<<"$body")" || fail "la búsqueda no devolvió una lista results"
[[ "$count" -gt 0 ]] || fail "la búsqueda de \"$query\" no devolvió resultados"
jq -e '.source.attribution == "Fuente: Portal de Datos Abiertos www.datos.gov.co"
  and .source.license == "CC BY-SA 4.0"
  and (.source.updated_at | type == "string" and length > 0)' <<<"$body" >/dev/null ||
  fail "la búsqueda no trae source con atribución, licencia y fecha"
echo "smoke: ok /v1/tenders?q=$query ($count resultados, source presente)"
