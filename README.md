# devkit

只有我们开发、测试与交付时用的工具，不进任何产物。规则见 launchpad 的 `docs/platform/gears.md` 第 1 节。

| 文件夹 | 内容 |
| --- | --- |
| `go/` | Go 模块 `github.com/ZhijieGears/devkit/go`，下面的工具 |

## commentcheck

查 launchpad 代码怎样写的第 10 节：注释只写代码之外的事实，写明出处。每段注释（相邻几行算一段）里要能认出一个出处：标准、法规或机构的编号（ISO、GB、ICAO、RFC、Orden……、表、节、附件），网址，书名号里的文件名，库或工具与版本号（`ogen v1.27.0`、`Go 1.27`），带单位的实测数（`18 ns`、`20%`、`64 KiB`），维基百科，带年份的文件（`(2019)`、`2023-10-13`）。认不出的报出来：要么补上出处，要么删掉（代码已经说清楚的）。

```sh
go run github.com/ZhijieGears/devkit/go/cmd/commentcheck@<版本> [路径…]
```

- 语言：Go（`go/parser`）、TypeScript、JavaScript、Rust、Python 的 `#` 注释；字符串里的 `//`、`#` 不算。
- 不算注释的：编译与检查的指令（`//go:`、`//nolint`、`eslint-disable`、`@ts-expect-error`、`# noqa`、`# type:` 等），Rust 要求写的 `SAFETY:` 与 `# Safety`，Python 的首行 `#!`；生成的文件（开头几行有 `DO NOT EDIT` 或 `@generated`）整个跳过；`.git`、`node_modules`、`vendor`、`target`、`dist`、`build`、`.venv` 不进。
- 有问题时退出码 1，读不了文件时 2。
- 查不到的：写了出处、内容却仍在复述代码的注释，Python 的文档字符串；这些留给审查。

## 版本

Go 模块的标签是 `go/vX.Y.Z`。Go 1.27.2。

## 许可证

Apache-2.0。
