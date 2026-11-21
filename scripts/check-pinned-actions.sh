#!/usr/bin/env bash
# Fails when a `uses:` line of a workflow does not pin its action to a full
# 40-character commit SHA: a tag can be moved to other code after review.
# Usage: scripts/check-pinned-actions.sh <workflows-dir>
set -euo pipefail

if [[ $# -ne 1 || ! -d "$1" ]]; then
  echo "uso: scripts/check-pinned-actions.sh <directorio de flujos>" >&2
  exit 2
fi

mapfile -t files < <(find "$1" -type f \( -name '*.yml' -o -name '*.yaml' \) | sort)
if [[ ${#files[@]} -eq 0 ]]; then
  echo "check-pinned-actions: no hay flujos en $1" >&2
  exit 1
fi

# A trailing "# v4.2.2" comment is allowed and kept for humans; the value
# itself, quoted or not, must end in @<40 hex>.
bad="$(awk '
  /^[[:space:]]*(-[[:space:]]+)?uses:/ {
    line = $0
    sub(/[[:space:]]+#.*$/, "", line)
    sub(/^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]*/, "", line)
    gsub(/["\047]/, "", line)
    if (!match(line, /@[0-9a-f]+$/) || RLENGTH != 41) printf "%s:%d: %s\n", FILENAME, FNR, $0
  }' "${files[@]}")"

if [[ -n "$bad" ]]; then
  echo "check-pinned-actions: acciones sin fijar a un SHA de 40 caracteres:" >&2
  echo "$bad" >&2
  exit 1
fi
echo "check-pinned-actions: ok (${#files[@]} flujos)"
