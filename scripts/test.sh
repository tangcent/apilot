#!/usr/bin/env bash
# test.sh — run tests for all Go modules
set -euo pipefail

MODULES=(
  api-collector
  api-formatter
  api-docmeta
  api-collector-go
  api-collector-java
  api-collector-kotlin
  api-collector-node
  api-collector-python
  api-formatter-curl
  api-formatter-json
  api-formatter-markdown
  api-formatter-postman
  api-formatter-yapi
  api-master
  apilot-cli
)

FAILED=()

# api-collector-kotlin depends on go-tree-sitter, which needs Go 1.23+.
# CI skips it on Go 1.22; mirror that here so local runs match CI.
go_version=$(go env GOVERSION 2>/dev/null || true)

for mod in "${MODULES[@]}"; do
  if [ "$mod" = "api-collector-kotlin" ] && [[ "$go_version" == go1.22* ]]; then
    echo "==> Skipping $mod (requires Go 1.23+, running $go_version)"
    continue
  fi
  if [ -f "$mod/go.mod" ]; then
    echo "==> Testing $mod..."
    if ! (cd "$mod" && go test ./...) 2>&1; then
      FAILED+=("$mod")
    fi
  else
    echo "==> Skipping $mod (no go.mod)"
  fi
done

if [ ${#FAILED[@]} -gt 0 ]; then
  echo ""
  echo "FAILED modules:"
  for m in "${FAILED[@]}"; do echo "  - $m"; done
  exit 1
fi

echo ""
echo "All tests passed."