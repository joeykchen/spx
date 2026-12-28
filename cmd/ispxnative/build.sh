#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
SPX_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd -P)"
. "$SCRIPT_DIR/../internal/macos_go_toolchain.sh"
. "$SPX_ROOT/tools/ixgo2/workspace.sh"

target=.
prefix=gdspx
if [[ "${1:-}" == --runtime ]]; then
    target=./runtime
    prefix=gdspx-runtime
    shift
fi
if [[ $# -gt 1 || ( $# -eq 1 && "$1" != --name ) ]]; then
    echo "Usage: $0 [--runtime] [--name]" >&2
    exit 2
fi

ixgo2_workspace "$SPX_ROOT"
configure_macos_go_toolchain >&2
cd "$SCRIPT_DIR"

GOOS="$(go env GOOS | tr -d '\r')"
GOARCH="$(go env GOARCH | tr -d '\r')"

case "${GOOS}" in
    darwin)  EXT="dylib" ;;
    linux)   EXT="so" ;;
    windows) EXT="dll" ;;
    *)
        echo "Unsupported OS: ${GOOS}" >&2
        exit 1
        ;;
esac

LDFLAGS=""
if [[ "${GOOS}" == "windows" ]]; then
    LDFLAGS="-extldflags=-Wl,--allow-multiple-definition"
fi

bridge="$prefix-${GOOS}-${GOARCH}.${EXT}"
if [[ "${1:-}" != --name ]]; then
    go build -tags=ixgo2_noreflect -buildmode c-shared -ldflags "$LDFLAGS" -o "$bridge" "$target" >&2
fi
printf '%s\n' "$bridge"
