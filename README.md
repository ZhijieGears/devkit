# devkit

只有我们开发、测试与交付时用的工具，不进任何产物。规则见 launchpad 的 `docs/platform/gears.md` 第 1 节。

| 文件夹 | 内容 |
| --- | --- |
| `go/` | Go 模块 `github.com/ZhijieGears/devkit/go`：`gearcheck`、`commentcheck`、`gearbench`；读 `candidates.yaml` 的包 `candidates`（launchpad 生成 Gear 总览时用同一份）；Gear 的 `bench/` 模块用的包 `bench`（下面 gearbench 的约定） |

## gearcheck

Gear 与共用库的全部检查，本地与 CI 跑同一个（CI 由 `ZhijieGears/.github` 的 `go-gear.yml` 调用，devkit 与 gearkit 自己由 `go-lib.yml`）。在克隆或 worktree 里的任何目录运行都行：它往上找到放着 `gear.yaml`（Gear）或 `.git`（共用库）的最近一层，在那里跑。

```sh
go run github.com/ZhijieGears/devkit/go/cmd/gearcheck@<版本> [-all | -since <提交>] [-race] [-tag v<版本>] [-wait <时长>]
```

| 步骤 | 什么时候跑 |
| --- | --- |
| `contract/` 里除了 `openapi.yaml` 只有 gearkit 的契约片段，每个都与 `go.mod` 里那一版 gearkit 带的一字不差（在 Gear 的模块里跑那一版的 `cmd/fragment` 写出应有的副本来比；gearkit README“契约片段”）：过期的报出用 `go generate ./gen/...` 刷新，不是那一版的片段的报出文件；生成的代码与契约一致；契约与上一次发布比没有破坏性改动，除非升了主版本（oasdiff；上一次发布的整个 `contract/` 从那个标签取出来比，引用的片段也是那时的） | 有 `contract/openapi.yaml`，且改了 `contract/`、`gen/` 或依赖 |
| 契约里 JSON 的属性名与参数名都是 snake_case（`header` 参数是 HTTP 头的名字，不查；`example`、`default`、`enum` 与 `x-` 下面是数据，不查），每个不合的报出行号与路径（JSON Pointer） | 有 `contract/openapi.yaml` |
| Gear 根包导出的 `Manifest`、`New`、`Open`、`Handler` 的形状与 launchpad 的 `templates/gear/go/gear.go` 一样（launchpad `docs/platform/gears.md` 第 7 节：每个 Gear 只有一种形状，没有数据的也收数据目录、不用它）：`var Manifest []byte`；`New(string, gearkit.Config) (*Gear, *gearkit.Units, error)`；`Open(string, gearkit.Config) (http.Handler, error)`；`Handler(*Gear) (http.Handler, error)`。只看类型（带导入路径，gearkit 用什么名字导入都行），不看参数名；不合的报出现在的与要的形状 | 有 `contract/openapi.yaml` |
| 模块整洁；govulncheck（只报代码真的调到的已知漏洞）；交出去的模块（`bench/` 以外）的依赖只许宽松的许可证（go-licenses；它认不出的依赖人工核对后按模块与版本登记在 [`licenses.txt`](go/cmd/gearcheck/licenses.txt)，换了版本要重新核对） | 改了 `go.mod` 或 `go.sum` |
| 每个 Go 模块照 [`golangci.yml`](go/cmd/gearcheck/golangci.yml) 做 lint 与格式检查（launchpad `docs/quality/checks.md` 列的检查器，含 govet；导出的标识符不要求文档注释，测试、`tests/make` 的用例生成器与 `bench/` 不跑 gosec）；每段注释写明出处（下面的 commentcheck）；`candidates.yaml` 的格式与已定的部分写全了没有（下面的“candidates.yaml”；功能名对不对功能目录，由 launchpad 的 `gears:sync` 核对）；`bench/` 以外每个 Go 模块的测试 | 每次 |
| 有 `bench/list` 或 `bench/native.yaml` 时，它们列的每个候选都要在 `candidates.yaml` 的同名部分里有同名的条目（`自己写` 对 `own: true`，`<名字>@<形态>` 对交付形态的那一行），同一个条目不能两处都列，全部不合的一起报出；`bench/` 下模块的测试（候选的正确性测试） | 改了 `bench/` 或 `candidates.yaml` |
| 初始化时分配的内存（launchpad `docs/platform/performance.md` 第 2 节，下面的“初始化时的分配”） | 有 `cmd/gear-<名字>/`，契约里已有操作 |
| 代码里用到的构建标签都在 `gear.yaml` 的 `build_tags` 里声明了，声明了的都有代码用到（下面的“构建标签”） | 每次 |
| 每个声明的构建标签再跑一遍：lint（`--build-tags <标签>`）与测试（`-tags <标签>`，与平常的测试是同一批模块；平常带 `-race` 时也带） | 有 `build_tags` |
| 竞态检测 | `-race`：只给有并发代码的仓库 |
| 发布标签与契约的 `info.version` 一致 | `-tag` |

- 一次报全：一步失败了后面的步骤照样跑，每个模块都跑，golangci-lint 同一行的几个问题都报（`uniq-by-line: false`）；最后列出失败的步骤，有一步失败就退出码 1。
- 默认只跑这个分支离开 `origin/main` 以来的改动（含没提交的）牵涉到的步骤；`-since <提交>` 从那个提交算（CI 推 `main` 时用推送前的提交）；`-all` 全部跑（打标签时）。算不出改动时全部跑（第一次推送、强制推送后推送前的提交不在了）。
- “整洁”与“生成的代码最新”比的是工具运行前后的文件，没提交的改动不算错。
- 本机装了同一版本的 `golangci-lint` 就用它，否则 `go run`。
- 同一台机器上几个 gearcheck 一起跑时，golangci-lint 排队（`run.allow-serial-runners`），不报 “parallel golangci-lint is running”。
- 有 `gearbench` 在量时先等它量完（共享它的锁）：开始等时与之后每分钟报一次锁在谁手里（进程号、量的是哪个仓库的哪些部分、从什么时候开始）。`-wait <时长>`（如 `15m`）给等待设上限，到了就报出锁在谁手里并以退出码 3 结束（检查失败是 1），不必在外面套 `timeout`；默认不设上限。

### 构建标签

要靠构建标签才编进来的部分（例如 image 的 `heic`：HEVC 要专利许可，由项目决定编不编）：

- **声明**：`gear.yaml` 顶层 `build_tags: [heic]`。CI 不用另写什么，gearcheck 照这一项多跑。
- **算“用到”的规则**：仓库里 Gear 自己的 Go 文件（`git ls-files`，不含 `gen/`；测试文件、`bench/`、`tests/make` 都算：一个只在带标签时编进来的测试文件，不声明就永远不跑）中，`//go:build` 表达式里的每个标签，加上 `casejson.Built["<标签>"]` 的每个键。不用声明的是工具链自己设的：`go tool dist list` 里的系统与架构、`cgo`、`gc`、`gccgo`、`unix`、`race`、`msan`、`asan`、`ignore`、`go1.N`、`goexperiment.*`。`purego` 这类由使用者传的标签也要声明。
- **怎样跑**：平常的步骤全跑完后，每个标签单独一轮（标签之间不组合）：lint 与测试各一遍。要 C 库的标签，CI 由 Gear 的 `ci.yml` 给 `go-gear.yml` 传 `apt-packages` 装上。

### 变异检查（`-mutate`）

launchpad `docs/platform/gears.md` 2.4 节：不在开发、发布与 CI 的流程里；一个 Gear 真正投入使用、要确认测试守得住时，由维护者定范围再手动跑。只做这一项，别的步骤不跑：

```sh
go run github.com/ZhijieGears/devkit/go/cmd/gearcheck@<版本> -mutate [-since <上次检查的提交> | -all] [-wait <时长>]
```

- **变异哪些**：Gear 自己的 `ops/` 下的 Go 文件（不含测试），只取 `-since` 那个提交以来改过的（含没提交的）；不给 `-since` 时从这个分支离开 `origin/main` 算，`-all` 是全部。跑完印出 `checked at <提交>`，下次把它交给 `-since`。没有要变异的文件时只印这一行。
- **`-since` 与 `-all`**：`-since` 只看改过的文件，`-all` 是 `ops/` 的全部；带大数据包的 Gear 全部跑一次要好几个小时（lexical 分 8 组约 7 小时 20 分），所以范围按要确认的操作定。
- **怎样跑**：[gremlins](https://github.com/go-gremlins/gremlins) v0.7.0（`go run`，版本钉在 gearcheck 里）：`--coverpkg ./ops/...` 让根包的用例测试算进 `ops/` 的覆盖，`--integration` 每个变异体跑整个模块的测试，加开 `INVERT_LOGICAL`（`&&` ↔ `||`），别的文件用 `--exclude-files` 排除；`--workers 2`：gremlins 默认按核数开 worker、不看 `GOFLAGS` 的 `-p`，每个 worker 每个变异体跑整套测试，带数据的 Gear 一个测试进程约 1.2 GB。
- **每个测试进程的内存有上限**：gearcheck 把自己的地址空间软上限（`RLIMIT_AS`）设成 4 GiB 再起 gremlins，gremlins 起的 `go test` 与测试进程都继承它，外面不用再套 `ulimit -v`。`i++` 变成 `i--` 这类变异体会让测试进程无限长大，没有上限时会占满共用的 `heavy.slice`、让整次运行被停；有了上限，它分配不到内存就退出，测试失败，算杀死。为什么是 4 GiB：Go 1.27.4 的程序（不带 `-race`）占的地址空间与实际用的相差不多，带数据的 Gear 一个测试进程约 1.2 GB，各 Gear 在 `ulimit -v 4194304` 下跑过变异检查、没有误杀。要更多的 Gear 出现时再加选项。
- **报什么**：存活的变异体（`lived:`）与没有测试走到的（`not covered:`），每个一行：文件、行、列、算子；有就退出码 1。每个要么补一个杀死它的用例，要么在它那一行或上一行写 `// equivalent mutant: <算子>[, <算子>…]: <为什么与原代码等价>`：这样说明了的不再报存活，印成 `equivalent:`，commentcheck 也认这种注释（launchpad `docs/quality/coding.md` 第 10 节）。超时的不算存活。
- **等价说明只认单行**：整条说明（算子与理由）写在同一行的一个 `//` 注释里，放在变异的那一行行尾，或紧挨在它上面的一行（那一行只有这条注释）。分成几行写的不认：gearcheck 只看那两行，续行里的理由与上面隔着别的注释的说明都找不到，照样报存活。理由长就写短，细节放进测试或提交说明。

  ```go
  // equivalent mutant: CONDITIONALS_BOUNDARY: n is never 0 here, so n > 0 and n >= 0 take the same branch
  if n > 0 {
  ```

  或者 `if n > 0 { // equivalent mutant: CONDITIONALS_BOUNDARY: n is never 0 here`。
- 与 `gearbench` 共用一把锁，量的时候等着。
- **为什么是 gremlins**：kb知识库 11.08.09 把它定为 Go 的默认；v0.7.0（2026-12-01）有人维护，go-mutesting 的原项目已停、分支没有发布版本；它有这一步要的全部选项与 JSON 输出。一次运行的成本是每个变异体一次 `go test`，用哪个工具造变异体都一样，所以自己写一个变异器只多出要维护的代码、不更省。taxcalc 的 `ops/`（1205 行，Go 1.27.4，2 个 worker）实测：不加 `INVERT_LOGICAL` 时 280 个变异体 177 s，内存最多 229 MB；加上它、只变异其中一个文件（30 个变异体）17 s。

### 初始化时的分配

构建 `cmd/gear-<名字>`，用 `GODEBUG=inittrace=1` 跑 `version`（启动、立刻退出），读每个包初始化时分配的字节数。环境里只给这一个变量：第一次读环境变量时 Go 把整个环境复制成一张表，记在最先读它的那个包头上，带着调用方的环境量，读数会随机器变（GitHub 的运行器上多出 13 KiB）。Python 的 Gear 对应的是 `python -X importtime`，第一个 Python 的 Gear 出现时再加。

- **上限**：Gear 自己的每个包 256 B；Gear 自己的 `gen/` 另加每个操作 512 B、契约里每个不同的 `pattern` 8 KiB。怎样定的（Go 1.27.4 实测）：`errors.New` 一个常量不分配（静态），包级的 `regexp.MustCompile(`\s`)` 最小也要 808 B、11 次，一个只有一项的 map 字面量约 340 B，所以 256 B 只留得下零头，建任何表、编译任何正则都超；ogen v1.27.0 生成的 `gen/` 在初始化时为每个操作建一个允许的头的 map（约 340 B），并编译契约里的每个 `pattern`（`^[A-Z]{2}$` 约 2.9 KiB，`^#[0-9A-Fa-f]{6}$` 约 4.5 KiB），没有推迟的选项（它的 `gen/_template/globals.tmpl`）：fuzzymatch 6 个操作 2048 B，identifier 17 个操作加一个 pattern 8656 B，barcode 2 个操作加一个 pattern 5536 B。
- **Gear 自己的包**（模块路径下的，含 `gen/`）超了就报错，不能豁免：把它建的东西放进加载单位。
- **`needs` 带进来的 Gear**（gear.yaml 的 `needs: [{gear, major}]`，模块 `github.com/ZhijieGears/<gear>`，主版本 2 起加 `/v<major>`）：它的 `gen` 包有同样的额度，按那个 Gear 自己的契约算（模块缓存里它的 `contract/openapi.yaml`，`go list -m` 找到的目录），超了报错、不能豁免；只链接进来的才算（`go.mod` 里没有它的，按网络调用，跳过）。它的别的包照“别的包”处理。
- **别的包**（标准库不查；不是 Gear 自己的、也不是哪个 Gear 的 `gen`）：每个最多 16 KiB 不用豁免；超过的要有豁免行，加豁免行先问维护者。怎样定的（Go 1.27.4 实测）：标准库的 `unicode` 自己就 13 KiB，ogen 运行时里的 shopspring/decimal 16640 B（identifier），16 KiB 放过建小表的包，拦下建大表的。每个 Go 的 Gear 都带的（ogen 的运行时包与它们的依赖）列在 devkit 的 [`init-allocations.txt`](go/cmd/gearcheck/init-allocations.txt)，Gear 自己的依赖列在 Gear 根上的 `init-allocations.txt`。一行一个：包、最多允许分配多少（`512B`、`64KiB`、`2MiB`）、理由；`#` 开头是注释。超过它那一行的上限就报错，要重新核对理由；Gear 的文件里不再需要的行（包不再超 16 KiB、或不再链接）也报出来删掉。改这两个文件是改检查的豁免，先问维护者。
- **别的包合计**：上一条的包（有没有豁免都算）初始化时一共最多 1 MiB，超了报错并列出最大的三个。
- 契约还没有操作时骨架拒绝启动，这一步跳过。

## candidates.yaml

launchpad `docs/platform/gears.md` 2.3 节要记的东西，在 `candidates.yaml` 里这样写。`candidates` 包读它：`Read` 查格式（launchpad 的 `gears:sync` 生成 Gear 总览时也用它，格式不对就生成不了），`File.Incomplete` 查已定的部分（`已选定`）写全了没有（只有 gearcheck 查：还在比的部分可以先只列候选与用例通过数）。不认识的字段报错。

```yaml
lang: go                       # main 的语言
load: {…}                      # 加载的读数，一轮，gearbench -load 写（下面的 gearbench）
functions:
  <功能目录里的功能名>:
    - part: <部分名>
      status: 已选定            # 未开始、进行中、已选定（合进了 main）；已发布不记，Gear 总览从最新一个有成功 Release 的标签推出
      country: ES              # 只适用于一个国家时
      note: <这部分做什么、怎样比>
      refs: [{title: <标准、法规或参照实现>, url: https://…}]
      search:                  # 五类各找到了什么（候选的 name），没有写 none；查过的来源
        standard: none
        complete: [zint]
        used: [zint, boombuler/barcode]
        best: {go: [boombuler/barcode], rust: [rxing], c_cpp: [zint], python: none, java: [zxing], javascript: none}
        new: none
        sources: [pkg.go.dev, crates.io, PyPI, Maven Central, npm, GitHub, kb知识库]
      strong: <复查时现有的实现已经足够强：判断与数字>   # 写了就不要 search
      delivery: {candidate: rxing, form: wasm, why: <为什么是这种交付形态>}
      rewrite: {condition: flawed, why: <为什么>}        # none、slow、cheap、flawed
      data: [holidays]         # 这一部分读的 gear.yaml 数据表
      data_sources: [{for: ES, title: BOE, url: https://…}]   # 按国家或语言拆开的数据，每个国家或语言的来源
      candidates:
        - {own: true, lang: go, cases: 12/12, ns: […], cpu: […], alloc: […], mem: […], chosen: true, uses: [<它用的库与版本>]}
        - {name: rxing, project: https://…, version: 0.9.4, lang: rust, license: Apache-2.0, roles: [measured, reference], fit: {extras: <它多支持的>, coverage: <覆盖的国家与语言>, released: 2025-11-02, commits: 87, license_use: project, deploy: <进程内/子进程/服务，要什么运行时与依赖，体积>, vulns: none}, cases: 12/12, ns: […], cpu: […], alloc: […], mem: […], out: slower, why: <为什么没选>}
        - {name: rxing, form: wasm, cases: 12/12, ns: […], cpu: […], alloc: […], mem: […], out: slower, why: <为什么没选>}
        - {name: zxing, project: https://…, lang: java, roles: [reference], fit: {…}, why: <明显落后的理由>}
```

| 字段 | 写法 |
| --- | --- |
| `country` | 只适用于一个国家的部分写这个国家（ISO 3166-1 两位）。一个部分最多一个 `country`（单个值，写成列表读不进来），所以按国家分别做的功能是每个国家一个部分；一份实现覆盖几个国家、只是数据按国家拆开的部分不写它，写 `data_sources` 与候选的 `coverage` |
| `search` | 2.3 节的五类：`standard`（标准组织或规范作者给的参照实现）、`complete`（功能最全）、`used`（使用最多）、`best`（`go`、`rust`、`c_cpp` 即 C/C++、`python`、`java`、`javascript` 各自最好的）、`new`（近两三年出现的）；每类是候选的 `name` 的列表，或 `none`。列出的名字都要是这一部分的候选（找到的每个项目都是候选）。`sources` 是查过的来源，不记搜索的关键词 |
| `strong` | 复查已有的部分时，现有的实现已经足够强的判断与数字（要有数字）；写了就不要 `search`，选中的实现要用例全过 |
| `rate` | `true`：这一部分按识别率比（模糊、倾斜这类输入谁都读不全）。这时 `strong` 不要求用例全过，要求选中的实现读对的不比任何测过的候选少 2% 以上的用例 |
| `provided` | 这一部分是由项目提供的表（launchpad gears.md 3.3 节），写明为什么：没有实现可比，读它的代码是读数据包的那一部分；它不列候选，也不写 `search`、`strong`、`rate`、`delivery` 与 `rewrite`，发布时只要这一项 |
| 候选的 `roles` | `measured`（实测）、`reference`（差分参照）、`blueprint`（重写的蓝本），一个或几个，只写实际起的作用；明显落后、没测也没当参照或蓝本的不写，只写 `why`。有读数的（它或它的交付形态）必须有 `measured`，有 `measured` 的必须有读数；有别的项目做候选时，至少一个是 `reference`；一个都跑不了时（都只有我们不运行的运行时），部分写 `no_reference: <为什么>`，与 `reference` 角色不并存，正确性由用例守住。`lang` 不是 `go`、也不是 `data` 的 `reference`（不论部分定没定）要把输出存在 `tests/sources/` 下（launchpad `docs/platform/gears.md` 2.4 节“差分核对留成测试”）：那里有一个 JSON 文件（子目录里的也算），顶层是对象，带头部 `"reference": {"name": <候选的 name，一字不差>, "version": <版本>, "runtime": <运行时与版本>, "settings": <调用方式与参数，可不写>}`，例如 `{"reference": {"name": "calamine", "version": "0.39.0", "runtime": "Rust 1.99.1"}, "entries": […]}`。`reference` 写成字符串（`"calamine 0.39.0 (Rust 1.99.1)"`）的不算，缺 `version` 或 `runtime` 的也不算；gearcheck 报出部分、候选与要改的文件。Go 的参照在正确性测试里直接跑，不用存；`lang: data` 的参照是标准给的表，不是实现，属于外部出处，由用例的 `source` 守着，也不用存 |
| 候选的 `fit` | 适配五项：`extras`（它多支持而我们没做的，没有写 `none`）、`coverage`（按国家或语言的部分：覆盖哪些国家与语言）、`released`（最近一次发布的日期 `YYYY-MM-DD`，从没发布写 `none`）、`commits`（近一年的提交数；闭源的候选看不到提交，写 `none`，维护情况由 `released` 判断）、`license_use`（`project` 能放进项目、`blueprint` 只能当蓝本、`none` 都不能）、`deploy`（部署成本）、`vulns`（OSV 查到的当前版本未修的漏洞，没有写 `none`）。功能范围的“用例过了几个”是 `cases` |
| 读数的形态 | 候选自己的条目上的读数是原生形态（在它自己的语言里、用那种语言惯用的工具测）；交付形态的读数各占一行：`{name: <同一个候选>, form: wasm \| cgo \| service, …读数}`，只写读数、`cases`、`chosen`、`out`、`why`、`note`，项目、版本、许可、适配与用途在候选自己的条目上。gearbench 与 `bench/list` 叫它 `<名字>@<形态>`（自己写的是 `自己写@wasm`） |
| `delivery` | 第一步领先的别的语言的候选（或用 Rust 重写的 `自己写`）选了哪种交付形态与为什么；测过交付形态的部分必须有，选的形态要有读数。选中的候选不是 Gear 的语言时，`chosen` 写在它交付形态的那一行 |
| `rewrite` | 要不要自己重写：`none` 不重写，或按 2.3 节第三步的哪一条：`slow`（最好的候选性能也明显不够）、`cheap`（重写的代价很低）、`flawed`（所有候选都有缺陷，而我们的没有）；`why` 必写。选中 `自己写` 而另有候选时不能是 `none` |
| `data` | 这一部分读的 gear.yaml 数据表：`data` 的包按名字归成表（`<表>-country-<国家>`、`<表>-lang-<语言>` 与 `<表>-common` 是同一张表，别的包名自成一张），`provided` 的每一项是一张表。每张表至少有一个部分写它，写的表都要在 gear.yaml 里；launchpad 的总览由此算出每个部分覆盖的国家与语言 |
| `data_sources` | 按国家或语言拆开的数据：每个国家（ISO 3166-1 两位）或语言（BCP 47）一条或几条来源 |
| 读数 | `cases`、`ns`、`cpu`、`alloc`、`mem`、`gpu`、`vram` 与顶层的 `load` 由 gearbench 写（下面的 gearbench）：耗时至少两轮、轮数相同，`mem` 一轮，`load` 一轮；有读数就要有 `cases`。`roles` 里的 `measured` 指有读数（计时过）；只跑了用例的候选只写 `cases` |
| 通过适配 | 一行通过适配：用例全过（按识别率比的部分：量过用例），且没有硬性缺陷——`out` 不是 `license`、`deploy`、`maintenance`、`vulns`，候选自己的条目的 `fit` 里 `license_use` 是 `project`、`vulns` 是 `none`（交付形态的行照它的候选的条目）。一个候选有一行通过就算一个，自己写的也算一个（launchpad `docs/platform/gears.md` 2.3 节“至少两个候选适配才计时”） |
| `out` | 没选中、用例全过的行写明为什么落选：`slower`（读数比选中的差，或明显落后、不测）或硬性缺陷 `license`、`deploy`、`maintenance`、`vulns`（与 `why` 一起写）。因为行为上的差别落选的没有这一项：补一个它过不了的用例（2.3 节“选定”），它就不再用例全过。选中的行不写；按识别率比的部分不要求 |
| `chosen`、`why` | 已定的部分正好一个 `chosen`，它要有读数；只有通过适配的候选不到两个时（计时的门槛），`chosen` 的那一行可以没有读数，但要在 `note` 或 `why` 里写明（“适配已定，不测”）；`rewrite` 是 `slow` 时没有这个例外，通过适配的别的候选也要有读数（先量它，才能判断它慢）。没通过适配的候选有没有读数都可以。其余每一行都写 `why`：没选的理由，没测的写明显落后的理由。还在比的部分里没测的候选只要 `name`、`project` 与 `lang`，跑过用例（有 `cases`）的再要 `version` 与 `license`；已定的部分每个不是 `own` 的候选（测过的与没测的一样）都要 `version` 与 `license`：项目从没发布过版本的 `version` 写 `none`，没有许可证的 `license` 写 `none` |
| `load` | 有 `bench/load` 的 Gear，有已定的部分（不算 `provided`）就要有：自己的实现的加载读数，一轮；计时门槛豁免的部分也一样（项目靠它选哪些单位改成懒加载） |

已定的部分，gearcheck 报出缺的每一项（`search` 或 `strong`、每个候选的 `version`、`license` 与 `fit`，起了作用的候选的 `roles`、没起作用的候选的 `why`、用例全过而落选的行的 `out`、`reference` 或 `no_reference`、`rewrite`、`delivery`、`load`）。查不出来的留给审查：五类找得全不全（由不知道名单的子代理核对，launchpad `gears/CLAUDE.md`）、按国家或语言拆开的部分有没有写 `data_sources` 与 `coverage`。

## commentcheck

查 launchpad 代码怎样写的第 10 节：注释只写代码之外的事实，写明出处。每段注释（相邻几行算一段）里要能认出一个出处：标准、法规或机构的编号（ISO、GB、ICAO、RFC、Orden……、表、节、附件），中国的公文文号（`财税〔2016〕36号`，方括号写成 `[2016]`、`［2016］` 的也认；`国家税务总局公告2023年第1号`），网址，书名号里的文件名，库或工具与版本号（`ogen v1.27.0`、`Go 1.27`、`python-stdnum 2.2`；名字是全小写的一个词时要写成 `v1.2`、`@1.2`、`==1.2` 或三段的 `1.2.3`，如 `holidays==0.110`、`zint 2.15.0`，因为“一个普通的词加两段的数”与 `stays 1.10` 这样的叙述分不开，不算出处），语言与只有主版本的版本号（`Java 25`、`C++ 20`），带单位的实测数（`18 ns`、`20%`、`64 KiB`），维基百科，带年份的文件（`(2019)`、`2023-10-13`），本仓库里存在的、不是代码的文件的路径（从仓库的根算，即放着 `gear.yaml` 或 `.git` 的那一层：`contract/openapi.yaml`、`tests/sources/calamine-read-xlsx.json`；`.go`、`.py`、`.ts`、`.rs` 这类代码文件不算，含 `..` 的不算）。认不出的报出来：要么补上出处，要么删掉（代码已经说清楚的）。

```sh
go run github.com/ZhijieGears/devkit/go/cmd/commentcheck@<版本> [路径…]
```

- 语言：Go（`go/parser`）、TypeScript、JavaScript、Rust、Python 的 `#` 注释；字符串里的 `//`、`#` 不算。
- 不算注释的：编译与检查的指令（`//go:`、`//nolint`、`eslint-disable`、`@ts-expect-error`、`# noqa`、`# type:` 等），Rust 要求写的 `SAFETY:` 与 `# Safety`，Python 的首行 `#!`，紧挨着 `import "C"` 的 cgo 前言（那是 C 代码）；生成的文件（开头几行有 `DO NOT EDIT` 或 `@generated`）整个跳过；`.git`、`node_modules`、`vendor`、`target`、`dist`、`build`、`.venv` 不进。
- 有问题时退出码 1，读不了文件时 2。
- 查不到的：写了出处、内容却仍在复述代码的注释，Python 的文档字符串；这些留给审查。

## gearbench

Gear 比性能时的计时测量（launchpad `docs/platform/gears.md` 2.3 节）：在 Gear 的克隆或 worktree 里的任何目录运行都行（它往上找到放着 `gear.yaml` 的那一层，在那里跑；`-write` 的路径照运行的目录算），量完把读数写进 `candidates.yaml`。

```sh
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> [-load] <部分名>…  # 测量并写回；-load 加量加载的读数（可以不带部分名）
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> -write bench/results/<那次> [<部分名>…]   # 只把已有的结果写回
go run github.com/ZhijieGears/devkit/go/cmd/gearbench@<版本> -check <部分名>…   # 不计时的检查，报“可以测了”之前跑
```

- **一台机器同一时间只量一个，量时不跑检查**：用 `/tmp/gearbench.lock` 排队（固定的路径，不随 `TMPDIR` 变：各个 worktree 把临时目录设到别处时排的仍是同一把锁），别的 Gear、别的 worktree 正在量时等它量完；`gearcheck` 共享同一把锁，量的时候检查等着，检查在跑时测量等着。量的时候在锁文件里记下进程号、`gearbench <部分名>… in <目录>` 与开始的时间，放开锁时清空；等着的一方开始等时与之后每分钟把它报出来（记录的进程已经不在时不信它）。
- **直接量，不等机器空下来**（理由见 launchpad `docs/platform/gears.md` 2.3 节“怎样测”）：每轮量完算这一轮里别的程序（全机的 CPU 减去这次测量自己起的进程）用了多少核，记在这一轮原始输出的最后一行，不重量；读数可疑的部分自己单独重测。要门槛的给 `-quiet <核数>`：每轮开始前别的程序 5 秒内平均超过它就等，每分钟报一次最忙的进程，一轮里超过它就作废重量（机器常驻的远程桌面与桌面环境约 0.3 核，编译、测试一来就是一两个核）。
- **电源模式**：开始时记下原来的模式、切到 performance，结束时（包括被 Ctrl-C 或 SIGTERM 停下）切回去；没有 `powerprofilesctl` 的机器不切。
- **轮次**：默认两轮（`-rounds`），每轮每个候选跑 5 次取中位数（`-count`）；每轮的原始输出写在 `bench/results/<日期>-<提交>/round-N.txt`（`-name` 改名），开头记电源模式、Go 版本、CPU、内核、提交与时间。
- **常驻内存只在第一轮量**：每个候选一个程序、跑 100 遍才量一次，轮与轮之间读数只差 0.1–4%（例如 8596992 与 8594400 B），再量一轮不多给信息；耗时与 CPU 时间照样每轮量，几轮之间的差就是波动。
- **`-check`**：不计时、不拿锁、不写任何文件、不切电源模式，子代理报“可以测了”之前跑。对点名的部分：核对候选与 `candidates.yaml`、写回能不能写（与下一条同一段代码）；`bench/compare` 的正确性测试与每个基准各跑一遍（`-benchtime 1x`），每个 Go 的候选报用例通过数，要计时的基准没跑到、不计时的（`bench/list` 里没有程序名）基准却跑了的都报错；每个原生候选的命令跑一遍（`GEARBENCH_MEM=1`），三种行缺了报错；每个常驻内存程序与 `baseline` 各跑三遍，取中位数，低于 `baseline` 超过两者三遍里的波动就报错（`baseline` 不能比候选重：多半是候选的程序少带了 Gear 共同的部分，或 `baseline` 在量之前多建了东西），在波动之内的记作 +0 B。原生命令的 `mem` 或 `alloc` 是负数也报错。有错退出码 1，全过印 `ready to measure`。
- **低于基线的读数写成 0，但说出来**：计时的测量里，常驻内存低于 `baseline`、原生命令的 `mem` 或 `alloc` 是负数时照旧写 0，并在最后的摘要里印一行 `warning:` 带原始的数，真的 0（不留堆的 Rust 库）与程序写错了才能分开；分不清时跑 `-check`。
- **先核对再量**：开始前跑 `bench/list`、读 `bench/native.yaml`，要量的候选在 `candidates.yaml` 里缺条目、或同一个条目两处都列了，就报出全部、不开始（与 gearcheck 的核对是同一个）。还要确认每个要量的候选（自己写的、Go 的与原生的）在它的部分下有一行单行的流式映射（`- {name: …, …}`），写回只认这种行：用写回的同一段匹配空跑一遍，写不进去的全部报出、不开始。
- **别的语言的候选按原生方式量**（2.3 节的第一步）：`bench/native.yaml` 列出每个这样的候选与跑它的命令，命令把它自己的基准工具（criterion、pyperf、C 的计时程序）的结果转成下面的行格式。版本要钉住：Rust 用 `Cargo.lock`，Python 在命令里写 `uv run --no-project --with <包>==<版本>`，Node.js 用 `package.json` 与 `package-lock.json`（`npm ci` 安装）。每轮在 Go 的候选之后各跑一次命令（样本由命令自己取，`-count` 只传给它参考），与 Go 的候选同样两轮、同一次运行、同一份原始输出；读数写进它在 `candidates.yaml` 里的条目。
- **加载的读数**（`-load`；launchpad `docs/platform/gears.md` 2.3 节）：只在第一轮里，`bench/load all` 与每个单位的 `bench/load unit <单位>` 各跑 `-count` 次，每次一个新进程，取中位数（一轮：加载的读数不是候选之间的比较）；只在启动时加载的方式下量。写成 `candidates.yaml` 顶层的 `load:`：`all: {ns, mem}` 是装上的全部单位在启动时一起加载，`units:` 每个单位一行 `{unit, ns, cpu, mem}`。每次整块重写，文件其余部分不变；没有这一块时加在 `functions:` 前面。只在比加载的性能、或加载的代码改了时量。
- **写回**：每个候选（原生的与交付形态的一样）的读数按轮记成 `ns`、`cpu`、`alloc` 的列表，`mem` 是只有第一轮一个数的列表（量过几轮的旧记录每轮一个数，也合格），用例通过数记成 `cases`；只改这个候选那一行里的这几项，文件其余部分逐字节不变。不计时的候选（`bench/list` 里程序名留空）只写 `cases`，那一行上以前量过的 `ns`、`cpu`、`alloc`、`mem` 原样留着（有 `measured` 角色的候选要有读数）。`candidates.yaml` 里还没有这个候选的条目时报错，先写好它的名字、项目、版本、语言与许可。不带部分名的 `-write` 只写那次测过的部分，那次量了加载的也写 `load:`。

Gear 的 `bench/` 模块按这些约定写，`gearbench` 才认得：

| 东西 | 约定 |
| --- | --- |
| `bench/list` | `go run ./list [<部分名>…]` 每个 Go 的对比程序跑的候选打一行，Tab 分隔：部分名、候选在这个部分里的序号、候选的列名（`candidates.yaml` 里的 `name`，`own: true` 的写 `自己写`，交付形态的读数写 `<名字>@<形态>`）、只带它的常驻内存程序名；不带部分名时列全部。没通过适配的候选不计时（launchpad `docs/platform/gears.md` 2.3 节），程序名留空（行尾是一个 Tab）：它只跑正确性测试、只写回 `cases`，`bench.Part` 不跑它；点名的部分里一个要计时的候选也没有（Go 的都没有程序名，也没有原生的候选）时，gearbench 拒绝计时，那个部分只量加载的读数（`-load`） |
| `bench/compare` 的基准 | 读环境变量 `PARTS`（换行分隔的部分名，空时全部）；每个部分 `b.Run(<部分名>, …)` 里调 `bench.Part(b, 候选)`：只给要计时的候选，每个带它在 `bench/list` 里的序号（`Index`）与每个用例一次调用（`Calls`，各候选的用例次序相同）。它为每个候选跑子基准 `c<序号>`（不计时的候选不给，别的候选的序号不变），报告 `ns/value`、`cpu-ns/value`、`B/value`、`allocs/value` |
| `bench/compare` 的正确性测试 | 名字含 `Correctness`；每个候选 `t.Logf` 一行 `CASES\t<部分名>\t<候选名>\t<通过>/<总数>` |
| `bench/native.yaml` | 别的语言的候选，一项一个：`{part: <部分名>, candidate: <candidates.yaml 里的列名>, dir: <bench/ 下的目录，默认 bench/>, run: [<命令>, <参数>…]}`。命令在 `dir` 里运行，环境里有 `GEARBENCH_COUNT`（Go 的候选每轮跑几次，给它参考）与 `GEARBENCH_MEM`（第一轮是 `1`，要量常驻内存）；它在标准输出打印（别的内容打到标准错误，或者不是这几种格式的行照样显示、不记）：`value <ns/value> <cpu-ns/value> <B/value>` 每个样本一行，gearbench 取中位数；`mem <字节>` 只在 `GEARBENCH_MEM=1` 时，是只带这个候选、跑完用例、释放用例之后比不带它的同一个程序多占的（与 Go 的 `footprint` 同义）；`mem` 与 `alloc` 印原始的差，低于基线就印负数，不要自己截成 0（gearbench 截，并报出来）；`cases <通过>/<总数>`。三项都要量：用那种语言里的办法（Rust 计数的全局分配器、Python 的 `tracemalloc`、C 的 malloc 钩子）。原始输出里记成 `native<Tab><部分名><Tab><候选><Tab><那一行>` |
| `bench/footprint/<程序>` | 每个候选一个只带它的程序，另有什么都不带的 `baseline`；`main` 只调 `bench.Footprint(读用例, 跑一个用例)`（`baseline` 跑的什么都不做）：读进用例，反复跑全部用例约 1 秒（让懒加载、对象池与缓存到稳定状态；遍数按第一遍的耗时算，最少 3 遍、最多 100 遍），**释放用例之后**再量堆，打印 `heap_bytes <字节数>`。候选经 cgo 在 C 的堆上分配时用 `bench.FootprintWith(读用例, 跑一个用例, 量 C 堆)`：从读用例之前到量完，第三个函数报的字节数涨了多少加进读数（例如 glibc 的 `mallinfo2`）。所以用例不算进任何一个，常驻内存记成它比 `baseline` 多的部分。在 `bench/` 下运行，只在第一轮跑 |
| `bench/load` | 有加载单位的 Gear 才有：`main` 只调 `bench.Load(open)`，`open(lazy)` 在装上的数据上建出 Gear（`lazy` 为真时全部单位懒加载，否则全部在启动时加载），返回它的加载单位——gearkit 的 `*gearkit.Units`（`Names`、`Load`；数据包由 `Units.Data` 登记进去）。`load list` 列出单位；`load unit <单位>` 在全懒的 Gear 上只加载这一个，量它的耗时、CPU 时间与堆的增量；`load all` 量全部在启动时加载地建出 Gear 的耗时与堆的增量。数据包在 mmap 里，不算堆 |

## 版本

Go 模块的标签是 `go/vX.Y.Z`。Go 1.27.4。

## 许可证

Apache-2.0。
