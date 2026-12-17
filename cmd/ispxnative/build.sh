#!/bin/bash
set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
SPX_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd -P)"
. "$SCRIPT_DIR/../internal/macos_go_toolchain.sh"
. "$SPX_ROOT/tools/ixgo2/workspace.sh"

case "$*" in
    "")         target=. ; prefix=gdspx ;;
    --runtime)  target=./runtime ; prefix=gdspx-runtime ;;
    *) echo "Usage: $0 [--runtime]" >&2; exit 2 ;;
esac

ixgo2_workspace "$SPX_ROOT"
configure_macos_go_toolchain
cd "$SCRIPT_DIR"

GOOS="$(go env GOOS)"
GOARCH="$(go env GOARCH)"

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

go build -buildmode c-shared -tags=ixgo2_noreflect -ldflags "${LDFLAGS}" -o "${prefix}-${GOOS}-${GOARCH}.${EXT}" "$target"
