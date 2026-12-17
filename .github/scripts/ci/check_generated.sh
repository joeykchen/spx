#!/usr/bin/env bash
# Regenerate the committed engine and interpreter bindings before running tests.
set -euo pipefail

if [ "$#" -ne 0 ]; then
  echo "usage: $0" >&2
  exit 2
fi
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.."
repo_root="$PWD"
bindings=(
  pkg/ispx/internal/hostgen/bindings_gen.go
  pkg/ispx/internal/hostgen/runtime/bindings_gen.go
  pkg/ispx/internal/hostgen/api.zip
  pkg/ispx/classes/classes_gen.go
)

# Never overwrite an edited, staged or untracked local binding.
pending=$(git status --porcelain --untracked-files=all -- "${bindings[@]}")
if [ -n "$pending" ]; then
  printf 'Commit or stash local binding changes before checking generated files:\n%s\n' "$pending" >&2
  exit 1
fi

# The archive contains compiler export data, including the Go patch version.
go_version=$(python3 -c 'import json, sys; print(json.load(sys.stdin)["toolchain"]["go"])' < internal/release/runtime.lock.json)
(
  cd internal/cmd/codegen
  SPX_MODULE_SRC="$repo_root/godot_modules/spx" go run .
)
go generate ./cmd/spx/internal/command/...
GOTOOLCHAIN="go$go_version" go generate ./pkg/ispx

git diff --exit-code

# Include untracked outputs: git diff alone misses newly generated files.
untracked=$(git ls-files --others --exclude-standard -- \
  internal/gdengine internal/engine/wrap pkg/spx/pkg/engine \
  godot_modules/spx cmd/spx/template/platform/webworker \
  "${bindings[@]}" cmd/spx/internal/command/builderai)
if [ -n "$untracked" ]; then
  printf 'Generated files are not tracked:\n%s\n' "$untracked" >&2
  exit 1
fi
