# Call before changing directory so a relative IXGO2_ROOT belongs to the caller.
# Use the root and one host module, keeping optional dependencies isolated.
ixgo2_workspace() {
    [ -n "${IXGO2_ROOT:-}" ] || return 0

    # Let Go quote the path. The -replace flag treats an @ in a directory as a version.
    ixgo2_format='{{if eq .Path "github.com/goplus/ixgo2"}}replace {{.Path}} => {{printf "%q" .Dir}}{{end}}'
    if [ ! -f "$IXGO2_ROOT/go.mod" ] ||
        ! ixgo2_replace=$(GOWORK=off go -C "$IXGO2_ROOT" list -m -f "$ixgo2_format") ||
        [ -z "$ixgo2_replace" ]; then
        echo "IXGO2_ROOT: expected module github.com/goplus/ixgo2 in $IXGO2_ROOT" >&2
        exit 1
    fi

    # Override both modules' relative replacements for this invocation only.
    ixgo2_tmp=$(CDPATH='' cd "${TMPDIR:-/tmp}" && pwd -P)
    GOWORK=$(mktemp "$ixgo2_tmp/spx-ixgo2.XXXXXX")
    export GOWORK
    trap 'rm -f "$GOWORK" "$GOWORK.sum"' EXIT
    sed -n '/^go /p' "$1/go.mod" > "$GOWORK"
    printf '%s\n' "$ixgo2_replace" >> "$GOWORK"
    go work edit -use="$1" -use="${2:-$1/cmd/ispx}"
}
