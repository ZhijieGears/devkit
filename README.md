# devkit

只有我们开发、测试与交付时用的工具，不进任何产物。规则见 launchpad 的 `docs/platform/gears.md` 第 1 节。

| 文件夹 | 内容 |
| --- | --- |
| `go/` | Go 模块 `github.com/ZhijieGears/devkit/go`：`gearcheck`、`commentcheck`、`gearbench`，以及读 `candidates.yaml` 的包 `candidates`（launchpad 生成 Gear 总览时用同一份） |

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
| 每个 Go 模块照 [`golangci.yml`](go/cmd/gearcheck/golangci.yml) 做 lint 与格式检查（launchpad `docs/quality/checks.md` 列的检查器，含 govet；导出的标识符不要求文档注释，测试与 `bench/` 不跑 gosec）；每段注释写明出处（下面的 commentcheck）；`candidates.yaml` 的格式（`candidates` 包：字段、状态、读数的轮数、没选的写理由；功能名对不对功能目录，由 launchpad 的 `gears:sync` 核对）；有 `bench/list` 时，它打印的每个候选都要在 `candidates.yaml` 的同名部分里有同名的条目（`自己写` 对 `own: true`），全部不合的一起报出；每个 Go 模块的测试 | 每次 |
| 竞态检测 | `-race`：只给有并发代码的仓库 |
| 发布标签与契约的 `info.version` 一致 | `-tag` |

- 一次报全：一步失败了后面的步骤照样跑，每个模块都跑，golangci-lint 同一行的几个问题都报（`uniq-by-line: false`）；最后列出失败的步骤，有一步失败就退出码 1。
- 默认只跑这个分支离开 `origin/main` 以来的改动（含没提交的）牵涉到的步骤；`-since <提交>` 从那个提交算（CI 推 `main` 时用推送前的提交）；`-all` 全部跑（打标签时）。算不出改动时全部跑。
- “整洁”与“生成的代码最新”比的是工具运行前后的文件，没提交的改动不算错。
- 本机装了同一版本的 `golangci-lint` 就用它，否则 `go run`。
- 有 `gearbench` 在量时先等它量完（共享它的锁）。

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
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> <部分名>…          # 测量并写回
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> -write bench/results/<那次> [<部分名>…]   # 只把已有的结果写回
```

- **一台机器同一时间只量一个，量时不跑检查**：用系统临时目录里的 `gearbench.lock` 排队，别的 Gear、别的 worktree 正在量时等它量完；`gearcheck` 共享同一把锁，量的时候检查等着，检查在跑时测量等着。
- **机器安静才量**：每轮开始前看别的程序（全机的 CPU 减去这次测量自己起的进程）5 秒内平均用了多少核，超过 `-quiet`（默认 0.5 核：机器常驻的远程桌面与桌面环境约 0.3 核，编译、测试一来就是一两个核）就等，每分钟报一次最忙的进程；一轮量完再算这一轮里别的程序用了多少，超过就作废重量，用量记在这一轮原始输出的最后一行。所以不用停下别的会话，空下来时自然会量。
- **电源模式**：开始时记下原来的模式、切到 performance，结束时（包括被 Ctrl-C 或 SIGTERM 停下）切回去；没有 `powerprofilesctl` 的机器不切。
- **轮次**：默认两轮（`-rounds`），每轮每个候选跑 5 次取中位数（`-count`）；每轮的原始输出写在 `bench/results/<日期>-<提交>/round-N.txt`（`-name` 改名），开头记电源模式、Go 版本、CPU、内核、提交与时间。
- **先核对再量**：开始前跑 `bench/list`，要量的候选在 `candidates.yaml` 里缺条目就报出全部、不开始（与 gearcheck 的核对是同一个）。
- **写回**：每个候选的读数按轮记成 `ns`、`cpu`、`alloc`、`mem` 的列表，用例通过数记成 `cases`；只改这个候选那一行里的这几项，文件其余部分逐字节不变。`candidates.yaml` 里还没有这个候选的条目时报错，先写好它的名字、项目、版本、语言与许可。不带部分名的 `-write` 只写那次测过的部分。

Gear 的 `bench/` 模块按这些约定写，`gearbench` 才认得：

| 东西 | 约定 |
| --- | --- |
| `bench/list` | `go run ./list [<部分名>…]` 每个候选打一行，Tab 分隔：部分名、候选在这个部分里的序号、候选名（`candidates.yaml` 里的 `name`，`own: true` 的写 `自己写`）、只带它的常驻内存程序名；不带部分名时列全部 |
| `bench/compare` 的基准 | 读环境变量 `PARTS`（换行分隔的部分名，空时全部）；子基准命名 `Benchmark<名字>/<部分名>/c<序号>`，报告 `ns/value`、`cpu-ns/value`、`B/value` |
| `bench/compare` 的正确性测试 | 名字含 `Correctness`；每个候选 `t.Logf` 一行 `CASES\t<部分名>\t<候选名>\t<通过>/<总数>` |
| `bench/footprint/<程序>` | 每个候选一个只带它的程序，另有什么都不带的 `baseline`；在 `bench/` 下运行，打印 `heap_bytes <字节数>`；常驻内存记成它比 `baseline` 多的部分 |

## 版本

Go 模块的标签是 `go/vX.Y.Z`。Go 1.27.4。

## 许可证

Apache-2.0。
