# devkit

只有我们开发、测试与交付时用的工具，不进任何产物。规则见 launchpad 的 `docs/platform/gears.md` 第 1 节。

| 文件夹 | 内容 |
| --- | --- |
| `go/` | Go 模块 `github.com/ZhijieGears/devkit/go`：`gearcheck`、`commentcheck`、`gearbench`；读 `candidates.yaml` 的包 `candidates`（launchpad 生成 Gear 总览时用同一份）；Gear 的 `bench/` 模块用的包 `bench`（下面 gearbench 的约定） |

## gearcheck

Gear 与共用库的全部检查，本地与 CI 跑同一个（CI 由 `ZhijieGears/.github` 的 `go-gear.yml` 调用）。在克隆或 worktree 的根目录运行：

```sh
go run github.com/ZhijieGears/devkit/go/cmd/gearcheck@<版本> [-all | -since <提交>] [-race] [-tag v<版本>]
```

| 步骤 | 什么时候跑 |
| --- | --- |
| 生成的代码与契约一致；契约与上一次发布比没有破坏性改动，除非升了主版本（oasdiff） | 有 `contract/openapi.yaml`，且改了 `contract/`、`gen/` 或依赖 |
| 契约里 JSON 的属性名与参数名都是 snake_case（`header` 参数是 HTTP 头的名字，不查；`example`、`default`、`enum` 与 `x-` 下面是数据，不查），每个不合的报出行号与路径（JSON Pointer） | 有 `contract/openapi.yaml` |
| 模块整洁；govulncheck（只报代码真的调到的已知漏洞）；交出去的模块（`bench/` 以外）的依赖只许宽松的许可证（go-licenses；它认不出的依赖人工核对后按模块与版本登记在 [`licenses.txt`](go/cmd/gearcheck/licenses.txt)，换了版本要重新核对） | 改了 `go.mod` 或 `go.sum` |
| 每个 Go 模块照 [`golangci.yml`](go/cmd/gearcheck/golangci.yml) 做 lint 与格式检查（launchpad `docs/quality/checks.md` 列的检查器，含 govet；导出的标识符不要求文档注释，测试与 `bench/` 不跑 gosec）；每段注释写明出处（下面的 commentcheck）；`candidates.yaml` 的格式（`candidates` 包：字段、状态、读数的轮数、没选的写理由、`same` 与 `load` 的读数齐不齐；功能名对不对功能目录，由 launchpad 的 `gears:sync` 核对）；`bench/` 以外每个 Go 模块的测试 | 每次 |
| 有 `bench/list` 时，它打印的每个候选都要在 `candidates.yaml` 的同名部分里有同名的条目（`自己写` 对 `own: true`），全部不合的一起报出；`bench/` 下模块的测试（候选的正确性测试） | 改了 `bench/` 或 `candidates.yaml` |
| 初始化时分配的内存（launchpad `docs/platform/performance.md` 第 2 节，下面的“初始化时的分配”） | 有 `cmd/gear-<名字>/`，契约里已有操作 |
| 竞态检测 | `-race`：只给有并发代码的仓库 |
| 发布标签与契约的 `info.version` 一致 | `-tag` |

- 一次报全：一步失败了后面的步骤照样跑，每个模块都跑，golangci-lint 同一行的几个问题都报（`uniq-by-line: false`）；最后列出失败的步骤，有一步失败就退出码 1。
- 默认只跑这个分支离开 `origin/main` 以来的改动（含没提交的）牵涉到的步骤；`-since <提交>` 从那个提交算（CI 推 `main` 时用推送前的提交）；`-all` 全部跑（打标签时）。算不出改动时全部跑（第一次推送、强制推送后推送前的提交不在了）。
- “整洁”与“生成的代码最新”比的是工具运行前后的文件，没提交的改动不算错。
- 本机装了同一版本的 `golangci-lint` 就用它，否则 `go run`。
- 有 `gearbench` 在量时先等它量完（共享它的锁）。

### 初始化时的分配

构建 `cmd/gear-<名字>`，用 `GODEBUG=inittrace=1` 跑 `version`（启动、立刻退出），读每个包初始化时分配的字节数。环境里只给这一个变量：第一次读环境变量时 Go 把整个环境复制成一张表，记在最先读它的那个包头上，带着调用方的环境量，读数会随机器变（GitHub 的运行器上多出 13 KiB）。Python 的 Gear 对应的是 `python -X importtime`，第一个 Python 的 Gear 出现时再加。

- **上限**：每个包 256 B；Gear 自己的 `gen/` 另加每个操作 512 B、契约里每个不同的 `pattern` 8 KiB。怎样定的（Go 1.27.4 实测）：`errors.New` 一个常量不分配（静态），包级的 `regexp.MustCompile(`\s`)` 最小也要 808 B、11 次，一个只有一项的 map 字面量约 340 B，所以 256 B 只留得下零头，建任何表、编译任何正则都超；ogen v1.27.0 生成的 `gen/` 在初始化时为每个操作建一个允许的头的 map（约 340 B），并编译契约里的每个 `pattern`（`^[A-Z]{2}$` 约 2.9 KiB，`^#[0-9A-Fa-f]{6}$` 约 4.5 KiB），没有推迟的选项（它的 `gen/_template/globals.tmpl`）：fuzzymatch 6 个操作 2048 B，identifier 17 个操作加一个 pattern 8656 B，barcode 2 个操作加一个 pattern 5536 B。
- **Gear 自己的包**（模块路径下的，含 `gen/`）超了就报错，不能豁免：把它建的东西放进加载单位。
- **别的包**（标准库不查）超过 256 B 的要有豁免：每个 Go 的 Gear 都带的（ogen 的运行时包与它们的依赖）列在 devkit 的 [`init-allocations.txt`](go/cmd/gearcheck/init-allocations.txt)，Gear 自己的依赖列在 Gear 根上的 `init-allocations.txt`。一行一个：包、最多允许分配多少（`512B`、`64KiB`、`2MiB`）、理由；`#` 开头是注释。超过它那一行的上限就报错，要重新核对理由；Gear 的文件里不再需要的行（包不再超、或不再链接）也报出来删掉。改这两个文件是改检查的豁免，先问维护者。
- 契约还没有操作时骨架拒绝启动，这一步跳过。

## commentcheck

查 launchpad 代码怎样写的第 10 节：注释只写代码之外的事实，写明出处。每段注释（相邻几行算一段）里要能认出一个出处：标准、法规或机构的编号（ISO、GB、ICAO、RFC、Orden……、表、节、附件），网址，书名号里的文件名，库或工具与版本号（`ogen v1.27.0`、`Go 1.27`），语言与只有主版本的版本号（`Java 25`、`C++ 20`），带单位的实测数（`18 ns`、`20%`、`64 KiB`），维基百科，带年份的文件（`(2019)`、`2023-10-13`）。认不出的报出来：要么补上出处，要么删掉（代码已经说清楚的）。

```sh
go run github.com/ZhijieGears/devkit/go/cmd/commentcheck@<版本> [路径…]
```

- 语言：Go（`go/parser`）、TypeScript、JavaScript、Rust、Python 的 `#` 注释；字符串里的 `//`、`#` 不算。
- 不算注释的：编译与检查的指令（`//go:`、`//nolint`、`eslint-disable`、`@ts-expect-error`、`# noqa`、`# type:` 等），Rust 要求写的 `SAFETY:` 与 `# Safety`，Python 的首行 `#!`，紧挨着 `import "C"` 的 cgo 前言（那是 C 代码）；生成的文件（开头几行有 `DO NOT EDIT` 或 `@generated`）整个跳过；`.git`、`node_modules`、`vendor`、`target`、`dist`、`build`、`.venv` 不进。
- 有问题时退出码 1，读不了文件时 2。
- 查不到的：写了出处、内容却仍在复述代码的注释，Python 的文档字符串；这些留给审查。

## gearbench

Gear 比性能时的计时测量（launchpad `docs/platform/gears.md` 2.3 节）：在 Gear 的克隆或 worktree 的根目录运行，量完把读数写进 `candidates.yaml`。

```sh
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> [-load] <部分名>…  # 测量并写回；-load 加量加载的读数（可以不带部分名）
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> -write bench/results/<那次> [<部分名>…]   # 只把已有的结果写回
```

- **一台机器同一时间只量一个，量时不跑检查**：用系统临时目录里的 `gearbench.lock` 排队，别的 Gear、别的 worktree 正在量时等它量完；`gearcheck` 共享同一把锁，量的时候检查等着，检查在跑时测量等着。
- **机器安静才量**：每轮开始前看别的程序（全机的 CPU 减去这次测量自己起的进程）5 秒内平均用了多少核，超过 `-quiet`（默认 0.5 核：机器常驻的远程桌面与桌面环境约 0.3 核，编译、测试一来就是一两个核）就等，每分钟报一次最忙的进程；一轮量完再算这一轮里别的程序用了多少，超过就作废重量，用量记在这一轮原始输出的最后一行。所以不用停下别的会话，空下来时自然会量。
- **电源模式**：开始时记下原来的模式、切到 performance，结束时（包括被 Ctrl-C 或 SIGTERM 停下）切回去；没有 `powerprofilesctl` 的机器不切。
- **轮次**：默认两轮（`-rounds`），每轮每个候选跑 5 次取中位数（`-count`）；每轮的原始输出写在 `bench/results/<日期>-<提交>/round-N.txt`（`-name` 改名），开头记电源模式、Go 版本、CPU、内核、提交与时间。
- **常驻内存只在第一轮量**：每个候选一个程序、跑 100 遍才量一次，轮与轮之间读数只差 0.1–4%（例如 8596992 与 8594400 B），再量一轮不多给信息；耗时与 CPU 时间照样每轮量，几轮之间的差就是波动。
- **先核对再量**：开始前跑 `bench/list`，要量的候选在 `candidates.yaml` 里缺条目就报出全部、不开始（与 gearcheck 的核对是同一个）。
- **同样的用例上比**：只给还在竞争的候选比——在 `bench.Part` 的候选上写 `Same: true`；已经因为别的原因出局的（要 cgo 而不允许、缺功能）不写，多量也不多给信息。写了的候选有的用例过、有的不过时，它与 `自己写` 的实现还在它通过的那些用例上各量一次，读数记在这个候选的 `same: {ns, cpu, alloc, own: {ns, cpu, alloc}}`（`own` 是自己写的在这些用例上的读数）；不再为此另立一个部分。哪些候选有 `same` 由那次测量里有没有这两组读数决定，候选的名单只写在 `bench/` 的代码里。
- **加载的读数**（`-load`；launchpad `docs/platform/gears.md` 2.3 节）：每轮里，`bench/load all` 与每个单位的 `bench/load unit <单位>` 各跑 `-count` 次，每次一个新进程，取中位数；只在启动时加载的方式下量。写成 `candidates.yaml` 顶层的 `load:`：`all: {ns, mem}` 是装上的全部单位在启动时一起加载，`units:` 每个单位一行 `{unit, ns, cpu, mem}`。每次整块重写，文件其余部分不变；没有这一块时加在 `functions:` 前面。只在比加载的性能、或加载的代码改了时量。
- **写回**：每个候选的读数按轮记成 `ns`、`cpu`、`alloc` 的列表，`mem` 是只有第一轮一个数的列表（量过几轮的旧记录每轮一个数，也合格），用例通过数记成 `cases`；只改这个候选那一行里的这几项（与 `same`），文件其余部分逐字节不变。`candidates.yaml` 里还没有这个候选的条目时报错，先写好它的名字、项目、版本、语言与许可。不带部分名的 `-write` 只写那次测过的部分，那次量了加载的也写 `load:`。

Gear 的 `bench/` 模块按这些约定写，`gearbench` 才认得：

| 东西 | 约定 |
| --- | --- |
| `bench/list` | `go run ./list [<部分名>…]` 每个候选打一行，Tab 分隔：部分名、候选在这个部分里的序号、候选名（`candidates.yaml` 里的 `name`，`own: true` 的写 `自己写`）、只带它的常驻内存程序名；不带部分名时列全部 |
| `bench/compare` 的基准 | 读环境变量 `PARTS`（换行分隔的部分名，空时全部）；每个部分 `b.Run(<部分名>, …)` 里调 `bench.Part(b, <自己写的序号或 -1>, 候选)`：每个候选给出每个用例一次调用（`Calls`，各候选的用例次序相同）、每个用例对不对（`Pass`）与要不要在同样的用例上比（`Same`）。它跑子基准 `c<序号>`（全部用例）与 `c<自己写>on<k>`、`c<k>on<k>`（候选 k 通过的用例，k 写了 `Same` 且有过有不过时），报告 `ns/value`、`cpu-ns/value`、`B/value` |
| `bench/compare` 的正确性测试 | 名字含 `Correctness`；每个候选 `t.Logf` 一行 `CASES\t<部分名>\t<候选名>\t<通过>/<总数>` |
| `bench/footprint/<程序>` | 每个候选一个只带它的程序，另有什么都不带的 `baseline`；`main` 只调 `bench.Footprint(读用例, 跑一个用例)`（`baseline` 跑的什么都不做）：读进用例，跑 100 遍，**释放用例之后**再量堆，打印 `heap_bytes <字节数>`。所以用例不算进任何一个，常驻内存记成它比 `baseline` 多的部分。在 `bench/` 下运行，只在第一轮跑 |
| `bench/load` | 有加载单位的 Gear 才有：`main` 只调 `bench.Load(open)`，`open(lazy)` 在装上的数据上建出 Gear（`lazy` 为真时全部单位懒加载，否则全部在启动时加载），返回它的加载单位——gearkit 的 `*gearkit.Units`（`Names`、`Load`；数据包由 `Units.Data` 登记进去）。`load list` 列出单位；`load unit <单位>` 在全懒的 Gear 上只加载这一个，量它的耗时、CPU 时间与堆的增量；`load all` 量全部在启动时加载地建出 Gear 的耗时与堆的增量。数据包在 mmap 里，不算堆 |

## 版本

Go 模块的标签是 `go/vX.Y.Z`。Go 1.27.4。

## 许可证

Apache-2.0。
