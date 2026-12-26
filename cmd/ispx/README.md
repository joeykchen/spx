# Web interpreter development

Each host has three commands. The preview compiles edits in the browser.
For publishing, the offline compiler writes `program.ixb` and a release sidecar on the build machine.
The browser runtime checks the pair without linking the compiler.

| Host | Web preview (`.`) | Offline compiler (`./compiler`) | Web runtime (`./runtime`) |
| --- | --- | --- | --- |
| SPX | [main_js.go](main_js.go) | [compiler/main.go](compiler/main.go) | [runtime/main_js.go](runtime/main_js.go) |
| SPX with Builder AI | [ai/main_js.go](ai/main_js.go) | [ai/compiler/main.go](ai/compiler/main.go) | [ai/runtime/main_js.go](ai/runtime/main_js.go) |

Both hosts pin the same ixgo2 version as SPX. Set `IXGO2_ROOT` to build
with a local checkout. The base host has no dependency on Builder AI.

The browser assets and JavaScript tests remain shared under `cmd/ispx/web` and `cmd/ispx/tests`.

Run these commands from the repository root.

```sh
# Build the local interpreter with AI (default).
bash cmd/ispx/build.sh

# Build the base interpreter.
bash cmd/ispx/build.sh --base

# Select the base profile through buildctl and installation.
SPX_ISPX_PROFILE=base make build-wasm
```

`SPX_ISPX_PROFILE` accepts `base` or `ai` and defaults to `ai`, including local installation. An explicit `--base` or `--ai` argument overrides that environment setting. Both variants write `cmd/ispx/ispx.wasm`.

Official GitHub release Web bundles (normal, worker, minigame, and miniprogram) and production and development npm packages use only the base interpreter. Builder builds its own AI-enabled interpreter.

Neither Web profile exposes `syscall/js` or `net/http` to game scripts. The
[host generator](../../pkg/ispx/generate.go) discovers APIs from the framework and its Go declarations.
Importing the library or the [Web adapter](../../pkg/ispx/web) leaves
JavaScript globals untouched. For a standalone preview, pass
`compiler.New().Compile` to `web.Init`. Pass `web.Bytecode()` to load a
published project instead. Both entry points use `web.InitBuilder` when
the host needs the username callback and Builder runtime marker.

Both AI Web commands call [transport.Init](ai/internal/transport/transport_js.go).
The preview and offline compiler share [ispxai.Extension](ai/internal/ispxai/host.go).
The runtime imports only the generated native adapters for that extension.

```go
// Source preview
opt := ispxai.Extension()
err := web.InitBuilder(compiler.New(opt).Compile)
```

```go
// Precompiled host with the same profile as the publisher
err := web.InitBuilder(web.Published(aihost.Host()))
```

A custom Builder module can own its generated package and transport
independently. Use `compiler.Compile(files, opt)` to compile in Go, or
`native.Main(compiler.Open, opt)` for a desktop launcher.

The [AI extension](ai/internal/ispxai/host.go) selects `Player`, `Break`
and `ErrTransportNotSet` for scripts. `ixgo2gen -extension` discovers the
supported methods of `ai.Player` while keeping package-level configuration such as
`SetDefaultTransport` in the host. The [compiler bindings](ai/internal/ispxai/bindings_gen.go)
contain the public declarations and both XGo spellings of `OnCmd`. The
[runtime bindings](ai/internal/ispxai/runtime/bindings_gen.go) contain the native
callback adapter. The generator follows the forwarding call in
Builder's generic method to find its registration helper. That helper
validates commands and decodes arguments. `ixgo2.NativeStruct` and
`reflectx.NamedTypeOf` preserve command names, nested fields and struct tags.

Run `make generate-ai` to regenerate only this extension or `make check-ai`
to verify it without writing files. It uses the
Web target and leaves the base interpreter's archive and bindings untouched.
The AI host reuses both framework and extension types across edits. Its implicit
import leaves the default procedure exit rules in effect.

The build script tests cover profile selection and failures without downloading Go dependencies.

```sh
python3 cmd/ispx/build_test.py
```

CI generates and validates the base interpreter, including the Web smoke. To test AI locally, select the Go version from `internal/release/runtime.lock.json` using `GOTOOLCHAIN`, put Node on `PATH`, and run the following commands.

```sh
cd cmd/ispx/ai
go test -tags ixgo2_noreflect ./...
GOMAXPROCS=1 GOOS=js GOARCH=wasm go test -tags ixgo2_noreflect -exec="\"$(go env GOROOT)/lib/wasm/go_js_wasm_exec\"" ./...
```

From the repository root, `make generate` generates bindings and runtime files, then formats all three modules. Use `make generate-runtime` to regenerate the host bindings, XGo type archive and CLI dependency metadata.

For a precompiled project, run `./tools/ixgo2/build.sh --publish [--ai] PROJECT OUTPUT_DIR`
from the SPX root. The script runs `./compiler`, then builds `./runtime` with the
bindings needed by that project. Ship `program.ixb`, the exact bytes of
`program.ixb.json`, and the original `assets/` tree together. Each specialized
Wasm checks the sidecar digest embedded at link time before loading the image.
The shared runner checks asset digests with Web Crypto over HTTPS or localhost.
An embedder calling `ispx_build` directly must verify external assets separately
and pass both release files and JSON resources to Wasm.

For a shared runtime, add `-manifest /tmp/program.ixb.json` and optionally
`-runtime-tags ixgo2_noreflect` to either compiler command below. The compiler
prints the digest of the sidecar. Use `-plan` in the same invocation to share
the final link. Generic runtimes retain support for image-only projects.

To produce only the bytecode, run one of these commands from the SPX root.

```sh
go -C cmd/ispx run ./compiler -o /tmp/program.ixb "$PWD/tutorial/01-Weather"
go -C cmd/ispx/ai run ./compiler -o /tmp/program-ai.ixb "$PWD/tutorial/01-Weather"
```

Add `-plan` to inspect the published image with the matching host bindings.
Both compilers reload the bytecode without executing initializers or scripts.
The report records the script target and the host profile (`spx` or
`spx-ai`). It describes static choices and contains no runtime measurements.

```sh
go -C cmd/ispx run ./compiler -o /tmp/program.ixb -plan /tmp/plan.json "$PWD/tutorial/01-Weather"
ixgo2 dump -html -plan /tmp/plan.json /tmp/program.ixb
```

Open `/tmp/program.ixb.html` locally. Regenerate the plan with the image after
editing a project so that function IDs continue to match.

To keep all bindings for a shared runtime, build the command directly with
`GOOS=js GOARCH=wasm go build -o ispx.wasm ./runtime` inside either module.
See [the publishing guide](../../pkg/ispx/README.md#向嵌入方交付预编译项目) for the files to deploy.

## Switching Builder AI between upstream and a fork

[ai/go.mod](ai/go.mod) is the source of truth for the Builder AI version and any temporary fork replacement. The CLI generates matching dependency metadata from it; do not edit `cmd/spx/internal/command/builderai/version_gen.go` by hand. Both interpreter modules use local SPX replacements for development.

When upgrading SPX before Builder AI supports the new version, first update the fork's SPX requirement and imports to the target version, then push that commit. Keep the AI module path as `github.com/goplus/builder/tools/ai`. A major SPX upgrade requires changing imports such as `/v4` to `/v5` inside the fork; a replacement alone cannot make those types compatible.

From the SPX repository root, select the fork and resolve a commit to a pinned Go module version:

```sh
ai_fork=github.com/joeykchen/builder/tools/ai
ai_fork_ref='<fork-commit-sha>'
ai_fork_version="$(go -C cmd/ispx/ai list -m -f '{{.Version}}' "$ai_fork@$ai_fork_ref")"

go -C cmd/ispx/ai mod edit \
  "-replace=github.com/goplus/builder/tools/ai=$ai_fork@$ai_fork_version"
go -C cmd/ispx/ai mod tidy
make generate-runtime generate-ai
```

Keep the `require` entry on the official module and use a versioned remote `replace` for the fork. The metadata generator rejects local directory replacements so generated projects can resolve the same dependency on other machines.

Once upstream supports the target SPX version, remove the replacement before updating the requirement:

```sh
ai_upstream_ref='<upstream-commit-or-version>'
go -C cmd/ispx/ai mod edit -dropreplace=github.com/goplus/builder/tools/ai
go -C cmd/ispx/ai get "github.com/goplus/builder/tools/ai@$ai_upstream_ref"
go -C cmd/ispx/ai mod tidy
make generate-runtime generate-ai
```

After either switch, run the AI native and WASM tests above, `go test ./cmd/spx/internal/command/builderai/...` from the repository root, and `bash cmd/ispx/build.sh --ai`. Commit the module files, generated CLI metadata, and AI adapter changes together. Changes to the upstream API may also require adapting the bridge and its tests.
