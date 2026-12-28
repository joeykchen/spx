#!/usr/bin/env bash
# Generate and check committed bindings before tests create unrelated outputs.
set -euo pipefail

if [ "$#" -ne 0 ]; then
  echo "usage: $0" >&2
  exit 2
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.."

SPX_MODULE_SRC="$PWD/godot_modules/spx" go -C internal/cmd/codegen run .
# Go export data in api.zip includes the compiler patch version.
go_version=$(python3 -c 'import json, sys; print(json.load(sys.stdin)["toolchain"]["go"])' < internal/release/runtime.lock.json)
GOTOOLCHAIN="go$go_version" SPX_GENERATE_CHECK=1 IXGO2GEN_CHECK=1 go generate ./internal/core/project ./pkg/ispx

changes=$(git status --porcelain --untracked-files=all)
if [ -n "$changes" ]; then
  printf 'Working tree is not clean after generation:\n%s\n' "$changes" >&2
  git diff HEAD
  exit 1
fi
