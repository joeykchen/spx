# Web interpreter development

The [preview](main_js.go) compiles edits in the browser. For publishing, the
[offline compiler](compiler/main.go) writes `program.ixb` and a release sidecar
on the build machine. The [Web runtime](runtime/main_js.go) checks the pair
without linking the compiler.

The browser assets and JavaScript tests are under `cmd/ispx/web` and `cmd/ispx/tests`.

From the repository root, run `make build-wasm` to install the Web interpreter
at `.spx/bin/ispx.wasm` by default. Set `SPX_BIN` to an absolute path to change
the installation directory. The installer copies the build toolchain's
`$(go env GOROOT)/lib/wasm/wasm_exec.js` to `.spx/bin/ispx/go.wasm.exec.js`.
By default, `spx runweb` and Web exports use this pair. Run `make build-wasm`
again after editing the interpreter or browser files. This leaves the installed
CLI and native library intact.

Set `IXGO2_ROOT` when using `tools/ixgo2/build.sh` to test a local ixgo2 checkout.

The Web interpreter does not expose `syscall/js` or `net/http` to game scripts. The
[host generator](../../pkg/ispx/generate.go) discovers APIs from the framework and its Go declarations.
Importing the library or the [Web adapter](../../pkg/ispx/web) leaves
JavaScript globals untouched. For a standalone preview, pass
`compiler.New().Compile` to `web.Init`. Pass `web.Bytecode()` to load a
published project. Both command entry points call `web.Main(loader)` to
install the Builder callbacks and keep the Wasm module alive. Call
`web.InitBuilder` directly to supply your own event loop.

Test the preview and publishing scripts from the repository root.

```sh
python3 tools/ixgo2/build_test.py
```

Run `make generate-runtime` from the repository root to regenerate the SPX host bindings and XGo type archive.

The default Web builds use `ixgo2_noreflect,ixgo2_nomemo,spx_interpreter`.
SPX leaves recursive memoization off. The `spx_interpreter` tag selects
generated monitor getters and VM sprite cloning on js/wasm. Omit this tag
for native Go projects with custom getters or field initializers.
Rebuild older previews with `tools/ixgo2/build.sh`.
Only a source preview has a `preview` prefix in `ispx.wasm.tags`. For custom
images with memoization, build the shared runtime without `ixgo2_nomemo`.

For a precompiled project, run `./tools/ixgo2/build.sh --publish PROJECT OUTPUT_DIR`
from the SPX root. The script runs `./compiler`, then builds `./runtime` with the
bindings needed by that project. Ship `program.ixb`, the exact bytes of
`program.ixb.json`, and the original `assets/` tree together. Each specialized
Wasm checks the sidecar digest embedded at link time before loading the image.
The shared runner checks asset digests with Web Crypto over HTTPS or localhost.
An embedder calling `ispx_build` directly must verify external assets separately
and pass both release files and JSON resources to Wasm.

For a shared runtime, add `-manifest /tmp/program.ixb.json` and optionally
`-runtime-tags ixgo2_noreflect` to the compiler command below. The compiler
prints the digest of the sidecar. Use `-plan` in the same invocation to share
the final link. Generic runtimes retain support for image-only projects.

To produce only the bytecode, run this command from the SPX root.

```sh
go -C cmd/ispx run ./compiler -o /tmp/program.ixb "$PWD/tutorial/01-Weather"
```

Add `-plan` to inspect the published image with the matching host bindings.
The compiler reloads the bytecode without executing initializers or scripts.
The report records the script target and the host profile (`spx`). It describes static choices and contains no runtime measurements.

```sh
go -C cmd/ispx run ./compiler -o /tmp/program.ixb -plan /tmp/plan.json "$PWD/tutorial/01-Weather"
ixgo2 dump -html -plan /tmp/plan.json /tmp/program.ixb
```

Open `/tmp/program.ixb.html` locally. Regenerate the plan with the image after
editing a project so that function IDs continue to match.

To keep all bindings for a shared runtime, build the command directly with
`GOOS=js GOARCH=wasm go build -o ispx.wasm ./runtime` inside `cmd/ispx`.
See [the publishing guide](../../pkg/ispx/README.md#向嵌入方交付预编译项目) for the files to deploy.
