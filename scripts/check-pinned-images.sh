#!/usr/bin/env bash
# Fails when a container image is not pinned by digest (@sha256:...): a tag
# can be pushed again with other content. Reads compose files (image:) and
# Dockerfiles (FROM and COPY --from); a FROM or --from that names an earlier
# build stage, and FROM scratch, need no digest.
# Usage: scripts/check-pinned-images.sh <compose.yaml|Dockerfile>...
set -euo pipefail

if [[ $# -eq 0 ]]; then
  echo "uso: scripts/check-pinned-images.sh <compose.yaml|Dockerfile>..." >&2
  exit 2
fi

# Written without regex intervals ({64}), which some awk builds lack.
pinned_fn='function pinned(ref) { return match(ref, /@sha256:[0-9a-f]+$/) && RLENGTH == 72 }'

compose_bad() {
  awk "$pinned_fn"'
    /^[[:space:]]*image:/ {
      ref = $0
      sub(/[[:space:]]+#.*$/, "", ref)
      sub(/^[[:space:]]*image:[[:space:]]*/, "", ref)
      gsub(/["\047]/, "", ref)
      if (!pinned(ref)) printf "%s:%d: %s\n", FILENAME, FNR, $0
    }' "$1"
}

dockerfile_bad() {
  awk "$pinned_fn"'
    function check(ref) {
      if (tolower(ref) == "scratch" || (tolower(ref) in stages) || ref ~ /^[0-9]+$/) return
      if (!pinned(ref)) printf "%s:%d: %s\n", FILENAME, FNR, $0
    }
    toupper($1) == "FROM" {
      i = 2
      while ($i ~ /^--/) i++
      check($i)
      if (toupper($(i + 1)) == "AS") stages[tolower($(i + 2))] = 1
      next
    }
    toupper($1) == "COPY" {
      for (i = 2; i <= NF && $i ~ /^--/; i++)
        if ($i ~ /^--from=/) check(substr($i, 8))
    }' "$1"
}

status=0
for f in "$@"; do
  if [[ ! -f "$f" ]]; then
    echo "check-pinned-images: no existe $f" >&2
    status=1
    continue
  fi
  case "$(basename "$f")" in
    *.yml | *.yaml) bad="$(compose_bad "$f")" ;;
    *Dockerfile* | *.dockerfile) bad="$(dockerfile_bad "$f")" ;;
    *)
      echo "check-pinned-images: no sé leer $f (se espera compose .yaml o Dockerfile)" >&2
      status=1
      continue
      ;;
  esac
  if [[ -n "$bad" ]]; then
    echo "check-pinned-images: imágenes sin digest @sha256:" >&2
    echo "$bad" >&2
    status=1
  fi
done
if [[ $status -eq 0 ]]; then
  echo "check-pinned-images: ok ($# archivos)"
fi
exit "$status"
