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
    if [ "$#" != 2 ]; then
        echo "Usage: $0 --publish PROJECT OUTPUT_DIR" >&2
        exit 2
    fi
    project=$(CDPATH='' cd "$1" && pwd -P)
    shift
fi
ixgo2_workspace "$SPX_ROOT"
# Web players use generated properties and VM cloning without memoization.
tags=ixgo2_noreflect,ixgo2_nomemo,spx_interpreter
out=${1:-"$SPX_ROOT/bin"}
if [ "$out" = --test ] && [ -z "$project" ]; then
    shift
    cd "$SPX_ROOT"
    go test -mod=readonly -tags "$tags" "$@" ./pkg/ispx/...
    go -C cmd/ispx test -mod=readonly -tags "$tags" "$@" ./...
    export GOMAXPROCS=1 GOOS=js GOARCH=wasm CGO_ENABLED=0
    runner="bash \"$(go env GOROOT)/lib/wasm/go_js_wasm_exec\""
    go test -mod=readonly -tags "$tags" -exec="$runner" "$@" ./pkg/ispx/...
    cd cmd/ispx
    go test -mod=readonly -tags "$tags" -exec="$runner" "$@" ./...
    exit 0
fi
mkdir -p "$out"
out=$(CDPATH='' cd "$out" && pwd -P)
# Check every destination before replacing any part of a previous build.
set -- ispx.wasm wasm_exec.js ispx.wasm.tags
if [ -n "$project" ]; then set -- program.ixb program.ixb.json "$@"; fi
for file do
    if [ -e "$out/$file" ] && [ ! -f "$out/$file" ]; then
        echo "Expected a file at $out/$file" >&2
        exit 1
    fi
done

ldflags="-s -w"
build_wasm() {
    GOOS=js GOARCH=wasm CGO_ENABLED=0 go -C "$module" build -mod=readonly -tags "$tags" \
        -trimpath -buildvcs=false -ldflags="$ldflags" -o "$work/ispx.wasm" "$@"
}

publish() {
    # Go matches overlay filenames literally. Resolve symlinks before generating.
    cd -P "$SPX_ROOT"
    export IXGO2GEN_IMAGE="$work/program.ixb" IXGO2GEN_OVERLAY="$work/overlay.json"
    digest=$(go -C "$module" run -mod=readonly ./compiler -o "$IXGO2GEN_IMAGE" \
        -manifest "$IXGO2GEN_IMAGE.json" -runtime-tags "$tags" "$project")
    ldflags="$ldflags -X github.com/goplus/spx/v4/pkg/ispx/web.releaseSHA256=$digest"
    go generate -run=ixgo2gen ./pkg/ispx
    build_wasm -overlay="$IXGO2GEN_OVERLAY" ./runtime
}

# Stage on the destination filesystem and install the readiness marker last.
(
    work=$(mktemp -d "$out/.ispx.XXXXXXXX")
    trap 'rm -rf "$work"' EXIT
    if [ -n "$project" ]; then
        publish
        marker=$tags
    else
        build_wasm .
        marker="preview $tags"
    fi
    cp "$(go -C "$module" env GOROOT)/lib/wasm/wasm_exec.js" "$work/wasm_exec.js"
    printf '%s\n' "$marker" > "$work/ispx.wasm.tags"
    cd "$work"
    mv "$@" "$out/"
)
