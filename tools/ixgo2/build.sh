#!/bin/sh
# Build the source preview or publish a project-specific bytecode runtime.
set -eu
export GOWORK=off
SPX_ROOT=$(CDPATH='' cd "$(dirname "$0")/../.." && pwd -P)
export SPX_ROOT
. "$SPX_ROOT/tools/ixgo2/workspace.sh"
project=
module="$SPX_ROOT/cmd/ispx"
if [ "${1:-}" = --publish ]; then
    shift
    if [ "${1:-}" = --ai ]; then
        module="$module/ai"
        shift
    fi
    if [ "$#" != 2 ]; then
        echo "Usage: $0 --publish [--ai] PROJECT OUTPUT_DIR" >&2
        exit 2
    fi
    project=$(CDPATH='' cd "$1" && pwd -P)
    shift
fi
ixgo2_workspace "$SPX_ROOT" "$module"
tags=ixgo2_noreflect
out=${1:-"$SPX_ROOT/bin"}
if [ "$out" = --test ] && [ -z "$project" ]; then
    shift
    cd "$SPX_ROOT"
    go test -mod=readonly -tags "$tags" "$@" ./pkg/ispx/...
    go -C cmd/ispx test -mod=readonly -tags "$tags" "$@" ./...
    export GOMAXPROCS=1 GOOS=js GOARCH=wasm CGO_ENABLED=0
    runner="$(go env GOROOT)/lib/wasm/go_js_wasm_exec"
    go test -mod=readonly -tags "$tags" -exec="$runner" "$@" ./pkg/ispx/...
    cd cmd/ispx
    go test -mod=readonly -tags "$tags" -exec="$runner" "$@" ./...
    exit 0
fi
mkdir -p "$out"
out=$(CDPATH='' cd "$out" && pwd -P)
build_wasm() {
    dest=$1
    shift
    GOOS=js GOARCH=wasm CGO_ENABLED=0 go -C "$module" build -mod=readonly -tags "$tags" \
        -trimpath -buildvcs=false -ldflags='-s -w' -o "$dest/ispx.wasm" "$@"
    cp -f "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$dest/wasm_exec.js"
    printf '%s\n' "$tags" > "$dest/ispx.wasm.tags"
}

if [ -z "$project" ]; then
    build_wasm "$out" .
    exit 0
fi

# Stage all four files before replacing the previous build.
work=$(mktemp -d "$out/.ispx.XXXXXXXX")
(
    trap 'rm -rf "$work"' EXIT
    # Go matches overlay filenames literally. Resolve symlinks the same way
    # in the framework and its nested host module.
    cd -P "$SPX_ROOT"
    export IXGO2GEN_IMAGE="$work/program.ixb" IXGO2GEN_OVERLAY="$work/overlay.json"
    go -C "$module" run -mod=readonly ./compiler -o "$IXGO2GEN_IMAGE" "$project"
    go generate -run=ixgo2gen ./pkg/ispx
    if [ "$module" = "$SPX_ROOT/cmd/ispx/ai" ]; then
        go -C "$module" generate -run=ixgo2gen ./internal/ispxai
    fi
    # This project's compiler leaves recursive memoization disabled.
    tags="$tags,ixgo2_nomemo"
    build_wasm "$work" -overlay="$IXGO2GEN_OVERLAY" ./runtime
    mv "$work/program.ixb" "$work/ispx.wasm" "$work/ispx.wasm.tags" "$work/wasm_exec.js" "$out/"
)
