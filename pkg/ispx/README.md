# 在 SPX 中使用 ixgo2

[ixgo2](https://github.com/joeykchen/ixgo2) 提供 XGo 前端和解释器。本包负责 SPX 的类型、事件、协程和资源。桌面与 Web 预览共用 SPX 的项目选源、脚本编译和运行配置。

## 在 Go 中直接运行

已有引擎环境的宿主或运行普通 XGo 脚本的工具，只需传入可信的项目文件系统。

```go
import (
    "io/fs"
    "github.com/goplus/spx/v4/pkg/ispx"
)

func run(dir fs.FS) (int, error) {
    return ispx.Run(dir)
}
```

`ispx.Run` 先调用 `ispx.Open`，成功后挂载资源并在新实例中初始化和启动。初始化或主函数调用 `os.Exit(n)` 时返回 `n, nil`。只调用 `Open` 可以拿到可复用的程序，不执行脚本，也不替换资源。资源挂载在进程内共享，请串行运行项目，并在引擎使用资源期间保持文件系统可用。

`ispx.Open` 和 `ispx.Run` 都接受可选的[配对扩展](#挂载扩展)。`ispx.Open` 根据目录中的文件选择加载方式。发布文件损坏时直接报错，不回退到旁边的源码。

| 目录中的发布文件 | 加载方式 |
| --- | --- |
| 有 `program.ixb.json` | 校验清单、配套的 `program.ixb` 和资源 |
| 只有 `program.ixb` | 加载独立的 v1 镜像。历史格式需要用源码重新编译 |
| 两者都没有 | 编译项目源码 |

根包会链接编译器。始终使用源码时调用 `compiler.Open`。纯播放器导入 `pkg/ispx/runtime`，用 `player.Open` 加载带清单的发布包或独立镜像。要求清单时调用 `player.NewReleaseHost().Open(dir)`。图形项目仍需由桌面或 Web 宿主启动匹配的引擎，见[宿主入口](#选择宿主入口)。

## 运行桌面项目

桌面和 Web 共用按 `js/wasm` 目标生成的脚本 API 和选源规则。默认使用 [go.mod](../../go.mod) 锁定的 ixgo2 版本。联调本地解释器时，可执行 `export IXGO2_ROOT=/path/to/ixgo2`。准备 Go 1.26 和[对应版本的 SPX 运行时](../../internal/release/runtime.lock.json)。以下命令均从 SPX 仓库根目录执行，临时设置的 `PATH` 只影响当前命令。

```sh
go build -o bin/spx ./cmd/spx
PATH="$PWD/bin:$PATH" spx run --spx "$PWD" --path ./tutorial/01-Weather
```

CLI 调用 Go 构建宿主，由 Go 缓存跟踪源码和嵌入文件的变化。独立安装可以复用配套的预构建宿主。把 `--path` 换成包含 `main.spx` 和 `assets` 的项目根目录即可运行自己的项目。

测量桌面吞吐量时，在项目副本的 `assets/index.json` 中将 `maxFPS` 设为 `0`，再通过 `--` 把参数传给 Godot。下面的命令关闭垂直同步并输出引擎帧率。项目脚本可能跨多个引擎帧完成一次绘制。

```sh
bin/spx run --spx "$PWD" --path /path/to/project -- --max-fps 0 --disable-vsync --print-fps
```

## 运行和导出 Web 项目

准备 Node.js 22 或更高版本。在项目目录执行 `spx run --mode web`，或从 SPX 仓库指定项目路径。

```sh
PATH="$PWD/bin:$PATH" spx run --mode web --path ./tutorial/01-Weather
```

命令会选择空闲的本机端口并打开浏览器。加 `--headless` 只打印地址。按 Ctrl+C 停止预览并删除临时目录。需要保留静态站点时，用 `-o` 指定项目外的新目录或空目录。站点包含可读的源码和资源。

默认情况下，`spx runweb` 和 `spx exportweb` 使用已安装的 Web 解释器和配套的 JavaScript。传入 `--spx /path/to/spx` 或设置 `SPX_ROOT` 后，CLI 从指定仓库构建宿主并加载对应的脚本。小游戏和小程序导出也支持指定源码目录。

已有预构建 Wasm 时，`--mode builder` 只复制文件。下面第一条命令预构建通用 Web 宿主，后续项目可直接执行导出步骤。两种模式均把 `index.html` 写到输出目录根部。

```sh
./tools/ixgo2/build.sh
site=$(mktemp -d)
PATH="$PWD/bin:$PATH" spx run --mode builder --path ./tutorial/02-Dragon -o "$site"
```

## 向嵌入方交付预编译项目

预览和发布各用一个 `ispx.wasm`。预览版内含编译器和运行时，能直接编译脚本。发布版由本机编译器生成 `program.ixb`，浏览器中的 `ispx.wasm` 只负责加载和运行字节码。[Web 宿主](../../cmd/ispx/web/game.js) 另行加载 Godot 的 `engine.wasm`。

当前使用 ixgo2 的 `.ixb` v1 格式。旧项目应从源码重新发布，同时替换 `program.ixb`、配套的 Wasm 文件和发布清单（如有）。每次发布选用独立输出目录。

```sh
./tools/ixgo2/build.sh --publish ./tutorial/01-Weather ./out/weather
```

发布命令在本机编译项目，通过 Go 构建覆盖文件裁剪宿主绑定，保留仓库中的通用生成物。输出目录包含配套的 `program.ixb`、`program.ixb.json`、`ispx.wasm`、`wasm_exec.js` 和 `ispx.wasm.tags`。

SPX 编译器默认关闭递归记忆化。源码预览、`make install WEB=1` 和按项目发布的 Wasm 均使用 `ixgo2_noreflect,ixgo2_nomemo,spx_interpreter`。`spx_interpreter` 仅在 js/wasm 上生效。监视器属性由生成的类型断言绑定，精灵脚本字段由 VM 克隆。Web 宿主从 JavaScript 文件表挂载项目，二进制资源由 Godot 加载，省去本地目录和 ZIP 下载器的自动注册。需要自定义 Go 属性、字段 `InitFrom` 或默认文件系统的 Go 项目应省略该标签。

预览的 `ispx.wasm.tags` 额外标明 `preview`，避免把只能加载指定项目的 Wasm 用于预览。旧预览需重新构建。加载启用了记忆化的自定义镜像时，请自行构建不带 `ixgo2_nomemo` 的共享运行时。

把同次发布的镜像、清单和原项目的 `assets/` 放进 Web 文件表。发布命令不复制资源，也不生成 HTML。项目专用 Wasm 嵌入了清单原始字节的 SHA-256，缺失、重新排版或混用清单都会导致加载失败。修改源码或资源后请重新发布。校验和用于发现损坏与混用，仍须信任发布来源。

| 清单字段 | 用途 |
| --- | --- |
| `image` | 记录格式、镜像 ID、脚本目标和启动入口。加载时逐项核对引用的宿主符号、签名、调用模式和生成的适配规则。 |
| `host`、`extensions` | 核对宿主和扩展身份，记录扩展模块版本。 |
| `tools`、`buildTags` | 追溯 Go、XGo、ixgo2、ixgo2gen、SPX、引擎及运行时构建标签。本地替换模块可能显示为 `(devel)`。 |
| `sourceSHA256`、`apiSHA256` | 分别标识编译器选中的源码与类型归档，便于区分源码和资源变更。 |
| `assets` | 按相对路径核对资源原始字节的 SHA-256。忽略隐藏文件、目录项和符号链接。 |

[Web 宿主](../../cmd/ispx/web/game.js) 在上传前用 Web Crypto 校验资源，需要 HTTPS 或 localhost 等安全上下文。自行调用 `ispx_build` 的宿主负责校验外部资源，将镜像、清单和项目配置以 `Uint8Array` 传给 Go。Go 链接时会在脚本初始化前核对镜像、入口和绑定。手写适配器改变参数语义时请更新 `ReleaseHost.Contracts` 对应的版本。

可以用 [Web 运行页](../../tools/ixgo2/web/README.md) 验证发布版。诊断性能时，用[离线编译器的 `-plan` 选项](../../cmd/ispx/README.md)导出宿主链接后的计划，再通过 `ixgo2 dump -html -plan plan.json program.ixb` 查看。计划文件仅用于诊断，运行时无需分发。

多个项目共用一个字节码运行时时，可以保留全部绑定。在仓库根目录执行下列命令。第一条用本机的 `./compiler` 编译项目，第二条构建浏览器加载字节码用的 `./runtime`。

```sh
go -C cmd/ispx run ./compiler -o /tmp/program.ixb "$PWD/tutorial/01-Weather"
GOOS=js GOARCH=wasm go -C cmd/ispx build -o /tmp/ispx.wasm ./runtime
```

## 选择宿主入口

通过 Go 导入路径选择能力。一个进程中也可以同时编译源码和加载字节码。只加载发布项目时，导入下面的 `runtime` 包即可。

```go
import (
    "github.com/goplus/spx/v4/pkg/ispx/compiler"
    player "github.com/goplus/spx/v4/pkg/ispx/runtime"
)
```

| 场景 | 从源码编译 | 加载字节码 |
| --- | --- | --- |
| 项目目录 `fs.FS` | `compiler.Open(dir, opts...)` | `player.Open(dir, register...)` 有清单时核对镜像和资源 |
| 内存中的项目 | `compiler.Compile(files, opts...)` | `player.LoadBytecode(data, register...)` |
| [桌面宿主](native/run.go) | `native.Main(compiler.Open, opts...)` | `native.Main(player.Open, register...)` |
| [Web 宿主](web/preview.go) | `web.Init(compiler.New(opts...).Compile)` | `web.Init(web.Bytecode(register...))` |

编译或加载成功后可以复用 `*player.Program`。用 `p.RunMain()` 启动项目，或用 `p.Instantiate()` 创建游戏对象。桌面游戏可在主函数返回后继续处理事件。Web 预览调用 `p.RunSession()`，在主函数返回或初始化失败后停用旧实例的回调。自定义宿主需要挂载资源时调用 `player.RegisterResources`。用 `compiler.MarshalBytecode(p)` 导出可发布的字节码。

桌面端在仓库根目录执行 `./cmd/ispxnative/build.sh` 构建源码宿主，加 `--runtime` 构建字节码宿主。自行处理退出码时使用 `native.Run(env, compiler.Open, opts...)` 或 `native.Run(env, player.Open, register...)`，在同一进程内串行启动项目。

导入包不会注册 JavaScript 全局函数。`web.Init` 显式发布 `ispx_build`、`ispx_start`、`ispx_stop` 和输入会话函数，Go 侧通过 `web.Build`、`web.Run` 和 `web.Shutdown` 管理。[Builder 宿主](web/bridge_js.go) 将 `web.Init` 换成 `web.InitBuilder`，额外注册 `xbuilder_set_username` 并设置 `ixgo2Runtime`。独立入口直接调用 `web.Main(compiler.New().Compile)` 或 `web.Main(web.Bytecode())`，它会完成 Builder 初始化并保持 Wasm 入口运行。

通用宿主的 `player.Open` 和 `web.Bytecode` 支持单独加载没有清单的 v1 镜像。要求完整发布目录时用 `player.NewReleaseHost().Open(dir)`，只验证内存中的镜像和清单时用 `player.NewReleaseHost().Load(data, sidecar)`。`player.LoadBytecode` 保留原始镜像加载功能。

需要在同一入口打开源码、独立镜像和完整发布包时，使用 `ispx.Open(dir, pairs...)` 或 `native.Main(ispx.Open, pairs...)`。自定义加载流程可调用 `host.OpenProject(dir, source)`。它依次支持完整发布包、仅有 v1 镜像的项目和源码目录。只有两个发布文件都不存在时才调用 `source`。传入 `nil` 可禁用源码编译。目录应在读取期间保持稳定。在支持 `fs.ReadLinkFS` 的文件系统上，指向缺失文件的清单链接会报错。

### 每局独立的输出

在 `RunMain` 或 `Instantiate` 前设置 `Program.InstanceConfig`。下例把脚本打印、标准流和未处理的脚本 panic 写入同一目标。复用代码时为每局配置自己的实例和写入器，运行期间不要修改共享的程序配置。

```go
p.InstanceConfig = ixgo2.InstanceConfig{
    PrintToStdout: true, Stdout: logWriter, Stderr: logWriter,
}
```

这里的 `ixgo2` 指 `github.com/joeykchen/ixgo2/runtime`。开启后，`print`、`println` 和 `fmt.Print` 系列写到实例标准输出，显式替换的格式化函数仍优先。结构化 panic 日志依次使用 `PanicOutput`、`Stderr`、开启上述选项后的 `Stdout` 和 SPX 默认日志。

设置 `InstanceConfig.Env` 或 `InstanceConfig.LookupEnv` 后，脚本的 `os.Getenv` 和 `os.LookupEnv` 先查询实例私有变量，缺失时才调用后备查询函数。仅接管 `os.Getenv` 时，可用 `InstanceConfig.Getenv`，显式注册的同名函数优先级最高。未设置任何环境选项时，直接运行程序的 `os.Getenv` 返回空串。桌面和 Web 启动器默认使用进程的 `os.Getenv`，会保留加载器指定的环境和观察钩子。

原生脚本挂起后可在不同线程或锁深度下恢复和取消。请串行操作同一实例，丢弃挂起的调用前执行 `Cancel`。可重入宿主函数可能运行在独立 goroutine 上，涉及引擎线程的操作仍需派发到主线程。

### 挂载扩展

`compiler.ReadFiles(dir)` 按默认宿主的 `gox.mod` 筛选源码。扩展新增类文件后缀时，请用 `compiler.Open(dir, opts...)`，让宿主先应用选项再读取目录。

只需注册宿主函数时，源码端用 `compiler.WithBindings(register)`，运行端直接传入 `register`。回调类型 `player.Registration` 是 `func(ixgo2.Bindings)` 的别名。需要直接配置宿主时传入 `func(h *xgo.Host) error`。选项按传入顺序生效。

需要包声明和隐式导入时，用 `ixgo2gen ext -runtime` 生成扩展。下面用 `ext` 表示源码端的扩展包，`extRuntime` 表示它的 `runtime` 子包。游戏和精灵可以直接使用包名，普通 XGo 文件需显式导入。包路径以 `/v2` 结尾时，默认名称仍取自包声明。需要指定别名时用 `As`。

宿主同时支持源码、独立镜像和发布包时，传入同一份扩展即可。`ispx.Open` 会根据目录内容使用对应的实现。

```go
pair := ext.Extension().As("extra")
program, err := ispx.Open(dir, pair)
```

直接运行时调用 `ispx.Run(dir, pair)`，桌面启动器可以直接写 `native.Main(ispx.Open, pair)`。只编译源码时使用编译端扩展。

```go
opt := compiler.WithExtensions(ext.ExtensionSpec().As("extra"))
program, err := compiler.Open(dir, opt)
```

可同时传入多个扩展。别名、包路径和绑定冲突时整个批次都会被拒绝。若宿主需要主动覆盖已有实现，可传入 `compiler.WithBindings` 或在自定义选项中调用 `h.AddPackage`。

离线构建端可导入 `github.com/goplus/spx/v4/pkg/ispx/publish`。同时编译和发布项目时，`compiler.ProjectExtensions` 从同一组声明得到编译选项与播放配置。即使项目没有扩展，也可以直接传入 `opts...`，构建器会复用默认宿主。

```go
opts, host, err := compiler.ProjectExtensions(ext.Extension().As("extra"))
if err != nil { return err }
pin, err := publish.Write(dir, host, xgo.ReleaseDir(dest), opts...)
```

独立播放器只需要扩展的运行时子包。

```go
host := player.NewReleaseHost(extRuntime.ExtensionSpec())
program, err := host.Open(dir)
```

`xgo.ReleaseDir(dest)` 选用上面的标准文件名，`xgo` 对应 `github.com/joeykchen/ixgo2/xgo`。需要自定义路径或执行计划时，传入 `publish.Outputs`。`publish.Write` 从最终镜像确定启动入口，自动记录 SPX 和引擎版本，返回清单的 SHA-256 摘要 `pin`。发布目录 `dest` 应已创建，并由调用方复制 `assets` 资源。播放器使用同一份扩展配置，自动装配包路径、绑定、适配器版本和退出规则。Web 端可将 `web.Published(host)` 传给 `web.Main`。发布清单记录扩展包所在模块的版本。

`player.NewReleaseHost()` 创建带 SPX 资源规则和入口的播放器，扩展可通过 `host.Extensions` 设置。需要独立修改配置时先调用 `host.Clone()`。只需要可修改的底层链接器时使用 `host.Host.Clone()`。手写适配器使用 `ExtraPaths`、`Registrations` 和 `Contracts`。发布和加载会对两种来源的扩展路径统一去重。可信的独立 v1 镜像可用 `host.LoadBytecode(data)` 加载。

`Program.OnInstance` 在默认钩子安装后、脚本初始化前运行，可覆盖默认处理。初始化期间调用 `os.Exit` 时，`RunMain` 返回退出码，`Instantiate` 返回 `*ixgo2.ExitError`，包括退出码为零的情况。

## Web 重编与重启

预览和编辑器可以用 `c := compiler.New(opts...)` 建立编译会话，串行调用 `c.Compile(files)`。脚本名称和内容都没变时，修改缩略图、测试文件或资源会复用已编译的程序。每次启动仍创建独立的游戏对象。编译失败会清除上次的入口。更换构建标签、目标或外部依赖后，请重新创建编译会话。Web 预览结束会中止旧实例，宿主仍需注销事件并释放所持的回调引用。

从仓库根目录运行以下命令，检查 Sand 脚本的 12 步模拟状态、随机数序列和字节码重载。

```sh
export SAND_ROOT="$HOME/Downloads/sand"
GOMAXPROCS=1 GOOS=js GOARCH=wasm go test -tags ixgo2_noreflect,ixgo2_nomemo,spx_interpreter -count=1 \
  -exec="bash \"$(go env GOROOT)/lib/wasm/go_js_wasm_exec\"" \
  -run '^TestSandTick$' ./pkg/ispx/compiler
```

## 带参数的事件

XGo 根据回调签名选择重载。以下代码放在精灵脚本中，场景里有名为 `Ball` 的精灵。

```go
onMsg (name, data) => {
    if name == "deliver" { println data }
}
onTouchStart "Ball", peer => {
    println peer.Name()
}
```

`onMsg (name, data) => ...` 接收所有消息，`onMsg "deliver", => ...` 只接收指定消息。可通过 `broadcast "deliver", 42` 或 `broadcastAndWait "deliver", 42` 传值。碰撞回调中的 `peer` 指向实际碰到的实例，可区分原型和克隆。按键和碰撞的多项过滤器使用列表字面量。

同一次方法调用中注册的事件共享捕获变量。重复调用该方法会创建独立的捕获环境。原生与 Wasm 回归见 [事件测试](compiler/events_test.go)，桌面引擎中广播、克隆和碰撞的联动测试见 [desktop_test.go](compiler/desktop_test.go)。

## 查询控件

舞台和精灵都可以直接用 XGo 的类型参数写法查询控件。下面使用 [Dragon 项目](../../tutorial/02-Dragon/) 已经声明的监控器。

```go
m := getWidget(Monitor, "monitor-1")
m.setXYpos 10, 20
m.show
```

脚本与原生项目共用[泛型查询入口](../../scene_objects.go)。生成器从类声明和泛型签名自动发现 `GetWidget`，按名称查找原生控件。在同一个脚本实例里，重复查询同一控件返回同一个 `*Monitor`。查找区分大小写，控件缺失或类型不符时沿用 SPX 的错误信息。

## 宿主边界

[编译入口](compiler/compile.go) 使用 ixgo2 的 `xgo.Builder` 和 `xgo.Editor` 选择源码、隔离扩展和复用编译结果。SPX 指定项目入口和程序类型。编译一次就可以多次实例化。下面的代码只运行脚本入口，无需开启引擎窗口。

```go
p, err := compiler.Compile(map[string][]byte{
    "main.spx": []byte("var score int\nscore = 40"),
    "Coin.spx": []byte("score += 2"),
})
if err != nil { return err }
game, err := p.Instantiate()
if err != nil { return err }
game.MainEntry()
game.Original("Coin").Main()
fmt.Println(*game.XGoFieldPtr("score").(*int)) // 42
```

`p.Instantiate()` 通过[生成的构造器](internal/hostgen/runtime/bindings_gen.go) 返回新的 `*classes.Game`。启动完整游戏用 `p.RunMain()`，短期会话用 `p.RunSession()`。ixgo2 负责检查工厂入口、创建实例、运行初始化和清理失败的回调。[SPX 运行入口](runtime/program.go) 只设置协程预算、异常报告和观察钩子。低层工具仍可用 `compiler.NewHost()` 取得独立的 XGo 宿主，并用 `player.NewProgram(code)` 给编译好的代码应用相同的执行策略。

`Instantiate` 内的同步挂载沿用本次调用的预算和取消信号。返回后直接调用 `MainEntry` 或精灵 `Main` 属于保留回调。默认每 4096 条指令向引擎协程请求下一段预算。在协程外运行长脚本时，预算耗尽会触发 `ixgo2.ErrBudget`。无窗口工具可在实例化前通过 `p.OnInstance = func(i *ixgo2.Instance) { i.SetCallbackYield(ixgo2.DefaultBudget, nil) }` 选用较大的有限预算。需要跨帧执行时使用 `RunMain` 或 `RunSession`。

`XGoFieldPtr` 暴露标量字段的实时地址，具名整数和浮点字段保留底层位宽。监视器和滑块在原生与 Web 解释模式下共享这些地址。生成器只为已声明的框架类型生成 Web 属性读取方法，其中包括 `Camera.Zoom`。`GetTargetProperty("Camera", "zoom")` 和舞台监视器优先查找项目中同名的字段或精灵，再使用舞台相机。

[离线发布器](../../internal/cmd/ispxbuild/compile.go) 用 `publish.Write` 一次生成镜像、发布清单和可选的执行计划。清单记录工具版本、扩展和资源摘要。需要完整发布物时使用 `--publish`，播放器用 `host.Open(dir)` 校验配套的 `program.ixb.json` 和资源。脚本运行时无需 Go 工具链。

生成器从 `gox.mod` 和启动入口推导[动态类](classes/classes_gen.go)。SPX 使用默认的类名、字段、克隆和分组四项能力。`classes.Game.Main` 通过 `XGot_Game_Main` 按声明顺序传入原始精灵。[精灵绑定](../../sprite_binding.go) 直接读取 `XGoClassName`，即使多个脚本共用同一个 Go 类型，也能按各自的类名加载资源。项目和精灵通过 [`XGoFieldPtr`](../../internal/core/project/reflect.go) 提供脚本字段的地址。

[舞台预检](../../game_prepare.go) 根据原生字段类型和已注册的脚本对象解析目标，无需复制 `Game`。[应用阶段](../../game_apply.go) 才初始化原生字段。脚本原型只重置 `SpriteImpl`，保留脚本实例和对象身份。运行时克隆通过 `XGoCloneMain` 从直接父对象继承状态。

舞台中的字符串条目按名称取原型，`sprite` 使用已绑定的对象，`sprites` 在所有元素初始化后一次写回。`XGoGroupClass` 声明的脚本分组优先于同名 Go 切片，通过 `XGoSetGroup` 发布。预检时记录组名和成员类型，应用时再向当前项目写回。空组清除旧内容，无需加载原型。[绑定测试](classes/classes_test.go) 在编译时检查生成类型是否满足 SPX 的字段、精灵和分组接口。

单个精灵和分组成员都可以用 `costumeIndex` 指定初始造型。省略时沿用原型，显式写 `0` 选择第一个造型，越界时也回退到第一个。没有默认动画时，唤醒精灵会保留这个初始造型。

启用自动触碰层时，预检会合并注册类名和本次舞台用到的类名，排序去重后按固定顺序分配 32 个可复用的层。例如，原生组 `Balls []*Ball` 可从切片推断出 `Ball`。即使复用缓存原型，非空组也会为 `Ball` 分配触碰层。这次推断不会修改注册表。

原生项目和脚本共用 [runtime_control.go](../../runtime_control.go) 中的循环、`Procedure` 和 `Warp`。生成器检查回调的使用方式和依赖，将同步调用回调的函数交给解释器在脚本协程内执行，等待时调用引擎的 `YieldLoop`。独立回放可以重新绑定这个引擎函数。

CLI 默认使用仓库 `bin` 内的一套宿主。升级后用 `./tools/ixgo2/build.sh` 更新 Web 宿主、配套的 `wasm_exec.js` 和构建标签记录。显式指定 `IXGO2_BUILDER_WASM` 时由调用方保证所选版本与站点匹配。

[生成器](generate.go) 检查 `Procedure` 的同步调用和恢复逻辑，并核对舞台与精灵的 `Stop` 方法。在 `ThisScript` 分支和恢复函数使用同一类型、同一值的常量信号时，生成器为源码和字节码宿主生成相同的退出规则。若无法验证，仍按正常的调用和异常处理流程执行。

ixgo2 检查回调、转发方法和句柄读取。若退出前没有副作用且句柄已挂载，调用点可以直接跳过整个包装函数，省去闭包和异常处理。参数表达式仍按原顺序求值。空接收者、未挂载或类型不符的句柄、调试器及观察相关方法的钩子都会保留原调用。发布时会把规则和源码的摘要写入字节码。加载时还会核对当前宿主的默认绑定和源码指纹。覆写相关绑定、摘要不匹配或镜像不含规则摘要时，仍执行原调用。回归测试见 [control_flow_test.go](compiler/control_flow_test.go) 和 [Sand 项目测试](compiler/projects_test.go)。

[字节码宿主](internal/hostgen/runtime/bindings_gen.go) 的 `NewHost()` 自动配置目标、绑定、退出规则和按需查询的适配器版本。扩展显式设置的 `ScopedExits` 优先，设置为空切片可关闭默认优化。

### 录制、回放与调试

旧宿主允许脚本引用下列函数。当前默认绑定保留了 `GetInputSessionStatus()` 和调试标志常量，以下调用仍有兼容性差异。

- `PrepareInputRecording` 和 `PrepareInputReplay` 为下一局准备输入。宿主需要在创建游戏前取得并管理一次性准备句柄。`FinishInputRecording` 和 `FinishInputRecordingJSON` 会结束录制。Web 宿主通过 [`startGame` 和 `stopGame`](../../docs/zh/dev/engine/input_replay.md#web-host-api) 统一控制这一过程，确保截图与回放数据同步完成。
- [`SetDebug`](../../runtime.go) 会修改共享的日志级别和默认调试标志，也会影响当前游戏与调度器。调试由宿主配置，项目脚本不能通过此函数修改其他项目继承的设置。
- [`EncodeInputReplay` 和 `DecodeInputReplay`](../../input_replay.go) 只处理数据。当前脚本包还缺少完整的 [`InputReplay` 类型](../../internal/core/input/replay.go) 及其帧、按键和鼠标事件，因此这两个函数也尚未接入。需要读写回放数据时可在 Go 宿主调用它们。

## 维护绑定

新增常规函数、舞台方法或精灵接口方法后，运行 `make generate-runtime`。生成器读取 [gox.mod](../../gox.mod) 和原生 `XGot_Game_Main(Gamer, ...Sprite)`，自动生成类、入口、字段、事件和对象绑定。[Web 监视器属性生成器](../../internal/cmd/propertygen/)直接读取 SPX 的 `Game`、`SpriteImpl` 和 Scratch 的 `List`、`Value`，收集零参数、单返回值的公开方法。宿主适配器的内部钩子和会挂起协程的 `WaitNextFrame` 不会成为监视器属性。可单独运行 `go generate ./internal/core/project` 更新属性表。

排查未导出的函数或方法时，可在 [生成命令](generate.go) 中加上 `-check -report-skipped`。生成器会把自动发现时跳过的符号、位置和类型原因写到标准错误，保留现有生成物。

新增根包顶级函数时，[TestScriptExports](compiler/bindings_test.go) 会检查脚本能否访问它。确认开放的函数加入测试中的审核名单。仅供宿主使用的函数在生成配置中排除，重新生成后运行 `go test ./pkg/ispx/compiler -run TestScriptExports`。

[生成命令](generate.go) 中的 `-xgolib` 复用 ixgo2 的 `stdlib/xgolib`，包括字符串、数值转换和字符串切片方法，例如 `"2.5".float` 和 `words.capitalize`。生成器把库的类型写入 `api.zip`，编译与重载字节码使用同一套绑定。

生成路径都相对 `pkg/ispx` 解析。

- `-o internal/hostgen -runtime` 生成[源码宿主](internal/hostgen/bindings_gen.go)、`api.zip` 和独立的[运行时绑定](internal/hostgen/runtime/bindings_gen.go)。源码宿主复用运行时适配器，编译器和类型归档只随源码入口引入。
- `-classpkg classes` 生成[动态类](classes/classes_gen.go)。用 `game.Original("Coin")` 取得原始精灵，找不到时返回 `nil`。`game.NewWork("Coin")` 创建属于该游戏的新精灵。用 `sprite.Owner()` 读取所属游戏。原生浅复制保留原游戏，不能作为另一局的克隆来源。调用 `XGoCloneMain` 或 `XGoSetGroup` 后，精灵才获得独立的脚本状态。

[Sprite 接口](../../sprite.go) 规定精灵的公共方法。旧脚本仍可通过 `SpriteImpl` 调用 [`move` 重载](../../sprite_transform.go)。[Scratch 兼容层](../scratchcompat/costume.go) 通过类型断言查找可选的 `ResolveCostumeNumber`。生成器只在具体类型上绑定这些方法。

[List](../../internal/core/scratch/list.go) 通过 `NewList` 和 `InitFrom` 生成复制逻辑。新增列表方法时，生成器会判断是否需要写回列表本身。例如，`Append` 改变切片长度，需要写回。`Set` 只更新已有元素，直接修改底层数组即可。[Value](../../internal/core/scratch/wrapped_value.go) 的构造、取值和赋值逻辑符合单层解包规则，生成器会自动复用脚本存储。

Scratch 兼容层的[背景](../scratchcompat/backdrop.go)、[造型](../scratchcompat/costume.go)、[声音](../scratchcompat/sound.go)接口函数由生成器自动选入脚本包。把这类函数和它们的接口、私有辅助函数放在同一个文件即可。若文件包含包级变量、`init()`、普通宿主 API，或依赖其他文件的私有实现或无法绑定的调用，生成器会打印 `skip source` 和原因。此时先检查文件依赖和生成结果。

宿主维护者在 [generate.go](generate.go) 集中管理脚本可见范围。`go generate` 通过 `GOFILE` 告诉生成器从这个文件读取规则。业务 Go 文件无需添加 `//ixgo:*` 注解。仅需同步更新显式引用的包和函数。

- 生成命令在 `--` 后显式开放 [Scratch 兼容包](../scratchcompat)。
- `//ixgo:exclude` 让调试、录制和回放控制函数只供宿主调用。

[广播](../../game_events.go)和[克隆](../../sprite_clone.go)接收原生对象。回调传回 `any` 时，运行时按当前实例还原已挂载的脚本对象，按生成的类型绑定恢复列表、值和颜色。纯脚本对象保持原有身份。

键盘 API 的 [`Key`](../../types.go) 跟随原生底层类型 `int64`。从旧版绑定迁移时，将显式声明的 `int` 按键变量、切片元素和回调参数改为 `Key`，需要整数时用 `int(key)`。使用旧键盘签名保存的字节码需要从源码重新编译。

桌面与 Web 共用 `compiler.Compile`。扩展可以独立修改绑定表、脚本包和归档字节。重编时，归档内容相同的项目复用已解析的类型，`SourceDirs` 中的依赖每次重新读取。日常编辑项目脚本可直接运行。修改框架 API 后，在仓库根目录重新生成并检查 `pkg/ispx/internal/hostgen` 和 `pkg/ispx/classes/classes_gen.go` 的差异。

```sh
make generate-runtime
./tools/ixgo2/build.sh
```

指定 `IXGO2_ROOT` 后，生成绑定、构建桌面宿主（`bash cmd/ispxnative/build.sh` 或加 `--runtime`）和构建 Web 宿主（`./tools/ixgo2/build.sh`）都会使用临时 Go 工作区。相对路径从运行命令的目录解析，命令退出时自动清理工作区。直接执行 `go` 命令仍按当前工作区或 `go.mod` 解析模块。

在仓库根目录运行以下命令，可用锁定的 Go 工具链校验生成物，保留本地文件不变。检查范围包括绑定、动态类和类型归档。

```sh
make check-runtime
```

## 验证

```sh
./tools/ixgo2/build.sh --test -v
go test -race ./internal/engine/coroutine
node tools/ixgo2/web/run.cjs "$site" 2 start
```

第一条命令在原生和 Wasm 环境编译仓库示例。设置 `SAND_ROOT` 指向解压后的 Sand 项目即可加入模拟回归测试。最后一条命令使用上一步的导出目录执行无头启动测试。更多用法见 [Web 测试说明](../../tools/ixgo2/web/README.md)。

设置 `IXGO2_SPX_RUNTIME` 为桌面引擎的绝对路径可运行引擎回归。再设 `IXGO2_RUN_EXAMPLES=1` 可在临时副本中启动全部示例。需要读取实际画笔纹理的测试还需在图形环境复测。
