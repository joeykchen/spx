# Call before changing directory so a relative IXGO2_ROOT belongs to the caller.
# Add a nested host module only when building a Web host.
ixgo2_workspace() {
    [ -n "${IXGO2_ROOT:-}" ] || return 0

    # Let Go quote the path. The -replace flag treats an @ in a directory as a version.
    ixgo2_module=github.com/joeykchen/ixgo2
    ixgo2_format='{{.Path}} => {{printf "%q" .Dir}}'
    if [ ! -f "$IXGO2_ROOT/go.mod" ] ||
        ! ixgo2_replace=$(GOWORK=off go -C "$IXGO2_ROOT" list -m -f "$ixgo2_format") ||
        [ "${ixgo2_replace%% *}" != "$ixgo2_module" ]; then
        echo "IXGO2_ROOT: expected module $ixgo2_module in $IXGO2_ROOT" >&2
        exit 1
    fi

    # Override the pinned version for this invocation only.
    ixgo2_tmp=$(CDPATH='' cd "${TMPDIR:-/tmp}" && pwd -P)
    GOWORK=$(mktemp "$ixgo2_tmp/spx-ixgo2.XXXXXX")
    export GOWORK
    trap 'rm -f "$GOWORK" "$GOWORK.sum"' EXIT
    sed -n '/^go /p' "$1/go.mod" > "$GOWORK"
    printf 'replace %s\n' "$ixgo2_replace" >> "$GOWORK"
    go work edit -use="$1" ${2:+"-use=$2"}
}
