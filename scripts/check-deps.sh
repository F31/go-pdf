#!/usr/bin/env bash
set -euo pipefail

# Core allows the standard library, golang.org/x/*, and ADR-approved modules.
# A new dependency must be approved by an ADR and added to this allow-list
# deliberately (see ADR-0015 for github.com/andybalholm/brotli).
if ! grep -qE '^require|^[[:space:]]+[a-zA-Z0-9./-]+[[:space:]]+v' go.mod; then
  echo "no external dependencies"
  exit 0
fi

bad=$(awk '
  /^require[[:space:]]*\(/ { inblock=1; next }
  inblock && /^\)/ { inblock=0; next }
  inblock && NF >= 2 { print $1 }
  /^require[[:space:]]/ && NF >= 3 { print $2 }
' go.mod | grep -vE '^(golang\.org/x/|github\.com/andybalholm/brotli$)' || true)

if [ -n "$bad" ]; then
  echo "dependency whitelist violation:" >&2
  echo "$bad" >&2
  exit 1
fi

echo "dependency whitelist ok"
