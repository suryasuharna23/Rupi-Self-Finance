#!/usr/bin/env bash
set -euo pipefail

for package in parser transaction; do
  profile="$(mktemp)"
  trap 'rm -f "$profile"' EXIT
  go test -tags integration -count=1 -coverprofile="$profile" "./internal/$package"
  percent="$(go tool cover -func="$profile" | awk '$1 == "total:" { gsub(/%/, "", $3); print $3 }')"
  if ! awk -v actual="$percent" 'BEGIN { exit !(actual >= 70) }'; then
    echo "internal/$package coverage ${percent}% is below 70%" >&2
    exit 1
  fi
  echo "internal/$package coverage ${percent}% >= 70%"
  rm -f "$profile"
done
