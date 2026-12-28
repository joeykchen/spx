# 用 SPX 的 Builder 运行页加载通用解释器

此目录提供了 Node 验证脚本和可本地预览的静态站模板。两端使用同一份项目源码和同一个 Builder 驱动。这里使用 SPX 仓库中的原始运行页和相同的接口，未启动完整的 Builder 编辑器。准备过程只复制文件，不为项目编译 Go 或 Wasm。通用 ispx.wasm 需要实现 Builder 的 ispx_build、ispx_start 和 ispx_stop 接口。

## 准备

保留本目录下配套的 .cjs 文件。安装 Node.js 22 或更高版本并取得 SPX v4 源码和对应的单线程 Web 运行时。本地验证使用 Node 26。运行时默认从 SPX 的 runtime.lock.json 解析版本，在 `.spx/bin` 或 `SPX_BIN` 指定的目录寻找 `gdspxrt<版本>_webnormal`，也可设置 IXGO2_WEB_RUNTIME。Go 加载脚本默认使用与 ispx.wasm 同目录的 wasm_exec.js 或安装包内的 ispx/go.wasm.exec.js，也可设置 WASM_EXEC。

```sh
export SPX_ROOT=/path/to/spx
export WASM_EXEC=/path/to/wasm_exec.js
node prepare.cjs /path/to/ispx.wasm /path/to/sand ./site
node run.cjs ./site 30 stress >stress.json 2>stress.log
```

site 必须为空或不存在。prepare.cjs 将 SPX 仓库中的 cmd/ispx/web/runner.html、game.js 及其依赖原样复制。site/project 包含可读的项目源码和资源，限本地使用。将项目路径替换为单个减号可生成不带项目的通用预览站。只在可信的本地项目上运行，Node 的 vm 上下文用于补足 DOM 接口。

验证[发布版](../../../pkg/ispx/README.md#向嵌入方交付预编译项目)时，用同一次发布的 `ispx.wasm` 、`program.ixb` 和 `program.ixb.json`，将镜像、清单与原项目的 `assets` 目录放在一起。准备出的站点可以运行和重启项目，源码编辑和切换项目仅在通用预览站开放。以下命令在 SPX 仓库根目录运行。

```sh
work=$(mktemp -d)
mkdir "$work/project"
cp -R tutorial/01-Weather/assets out/weather/program.ixb out/weather/program.ixb.json "$work/project/"
node tools/ixgo2/web/prepare.cjs out/weather/ispx.wasm "$work/project" "$work/site"
node tools/ixgo2/web/run.cjs "$work/site" 2 start
```

也可以对不同的本地目录反复使用同一份通用站点。最后一个参数会指定本次要读取的项目，不修改站点内容。

```sh
node prepare.cjs /path/to/ispx.wasm - ./generic-site
node run.cjs ./generic-site 30 stress /path/to/sand
node run.cjs ./generic-site 2 start /path/to/other-project
```

## 生命周期与重新构建

驱动通过 runner.html 暴露的 initEngine、initGame、startGame 和 stopGame 控制生命周期。命令行测试均传入原始项目字节和时间戳。run.cjs、compare.cjs 和 wide.cjs 检查每次构建的所有输入字节、时间戳及 Wasm 实例复用情况。后两者还检查原样重启时的上传列表为空。

- start 可验证其他项目。第一次引擎更新用作预热，之后至少要有一次更新。若项目自行以 0 退出，即便还没有测量帧，也会立即返回 `exitCode: 0`。非零退出或在持续采样模式中提前退出都会报错。
- sand 适用于提供方法完成计数的 Sand 项目，等待模拟和绘制都已执行后再计时，不注入操作。
- stress 在 sand 的基础上每 3.8 秒切换材料，向 SPX 输入快照提供鼠标位置，并发送真实的鼠标按下和释放事件。持续至少 10 秒时会检查提交的画笔指令中是否出现沙、水、岩三种颜色。

sand 和 stress 要求宿主标识为 `builder-bytecode`。驱动在引擎启动前设置 globalThis.ixgo2Watch，宿主在对应方法成功返回时通知 globalThis.ixgo2Method(name)。Sand 的测量点为 tick_particles_1a092697 和 render_entire_screen_ae2cb0a6。

## 统计与限制

Node 在本地读取 runner.html 及其脚本，不进行网络请求。实际运行的是 Godot 和 Go 两个 Wasm 模块。无头模式使用 Dummy 渲染和音频，忽略一个声像设置回调，以 60 Hz 时钟模拟浏览器调度并跳过错过的刷新。无法验证 WebGL 光栅化、音频或浏览器合成性能。

- measured 记录整个测量区间的引擎更新、模拟步、绘制完成次数及每秒频率。p95ms 为相邻完成时刻间隔的第 95 百分位数。
- perSecond 给出每个完整秒的计数。latestWindow 记录最近 10 秒。callbackMeanMs 和 callbackP95Ms 仅统计引擎更新回调从进入到返回的时间。
- history 含 initGame 载入和构建用时、启动用时、从 initGame 到首次更新及模拟和绘制回调返回的用时，以及停止时各标记累计次数。penRGB 表示引擎收到的画笔颜色，不能替代屏幕像素验证。

## 本地浏览器预览

```sh
python3 -m http.server 8000 --bind 127.0.0.1 --directory ./site
```

打开 http://127.0.0.1:8000/。页面在同源 iframe 内直接加载 runner.html，正常启用浏览器 WebGL。选择“打开项目目录”可以在同一解释器中切换到本地 SPX 项目。直接选择包含 main.spx 和 assets 的目录。切换和编辑不需要在浏览器端安装 Go、Node.js 或 XGo。

顶部栏显示最近 10 秒的统计，切换回前台时重新计时。浏览器与命令行都读取根目录中的 `.spx`、`.xgo`、`.gop`、`.gox` 与 `.json` 文件以及 assets 目录。选择“编辑源码”可编辑脚本，点击“应用并重启”后生效。改动仅保留在当前页面，刷新后恢复。

## 比较两份 ixgo2 构建

```sh
node compare.cjs /path/to/baseline /path/to/candidate /path/to/sand 6 >comparison.json
```

两个站点须使用一致的 SPX runner、Go 加载器和 Godot 引擎文件，并分别提供各自的通用 `ispx.wasm`。此脚本用于原始的 46 文件 Sand 样例。按轮次交替启动顺序，每次用全新的 Node 进程。首次运行与原样重启各等待三个引擎更新，检查解释器实例是否复用，另计 `initGame`、`ispx_build`、`startGame` 和首个更新返回。启动时间不含网络延迟，停机后的等待时间单独排除。完整沙盘绘制与负载测试使用 `run.cjs`。

## 验证构建、包体和示例

在相同站点上仅更换解释器。以下命令在本目录执行。使用已解压的本地项目和匹配的 SPX 源码目录。

```sh
node run.cjs "$BASELINE_SITE" 20 drag "$SAND_ROOT" >baseline.json
node run.cjs "$CANDIDATE_SITE" 20 drag "$SAND_ROOT" >candidate.json
node wide.cjs "$BASELINE_SITE" "$CANDIDATE_SITE" "$SAND_ROOT" --pairs 4 >wide.json
node size.cjs "$BASELINE_SITE/ispx.wasm" "$CANDIDATE_SITE" >size.json
python3 examples.py "$SPX_ROOT" "$CANDIDATE_SITE" ./sample-results --seconds 3
```

- `idle` 和 `drag` 都关闭解释器特有的诊断通知。两版都从 Sand 的画笔批次中识别一次完整的外框。画笔先移至 (−200, −100)，落笔后依次到 (200, −100)、(200, 140)、(−200, 140)、(−200, −100)，最后抬笔。匹配状态跨批次保存。统计首个外框后的完整绘制次数，另计引擎更新频率。若修改过 Sand 的画框代码，需同步修改判定条件。该信号表示画笔命令已提交给引擎，实际显示仍需浏览器检查。
- `idle` 和 `drag` 按实际输入记录入口文件的 SHA-256，`mainSHA` 对应 `main.spx`，`bytecodeSHA` 对应 `program.ixb`。目录中同时存在两者时会记录两个摘要。
- `drag` 从首个外框后按墙钟选择材料和拖动，达到 12 秒时要求检测到沙、水、岩的颜色。采样点随引擎更新数变化。`idle` 不注入输入。跨版本比较时可交换运行顺序，保留原始项目的帧率上限。
- `wide.cjs` 复用引擎，只调用 `initGame`，首次构建后原样连续构建 10 次，测量耗时和内存。用 `--smoke` 替换 `--pairs 4` 可快速检查两版的首次和重复构建。线性内存是 Wasm 已扩展的容量，RSS 是 Node 进程整体驻留内存。
- `size.cjs` 按文件估计 gzip 6 和 Brotli 5 下的包体，使用同一站点静态文件，仅替换 `ispx.wasm`。压缩大小与实际请求耗时需分开看。
- `examples.py` 依次测试 SPX `test` 和 `tutorial` 下每份含 main.spx 的工程，支持通过 `--baseline DIR` 额外指定一份基准构建并交替改变运行次序。记录编译错误、启动耗时、引擎更新、回调耗时及自检消息。短时观察不验证所有交互。
