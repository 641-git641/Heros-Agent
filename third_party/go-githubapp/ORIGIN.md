# go-githubapp（最小代码集拷贝）

- 上游仓库：<https://github.com/palantir/go-githubapp>
- 固定版本：`v0.47.2`
- 固定 commit：`29c95a112eafd2080c069121711cf36f00e993c0`
- 许可证：Apache-2.0（原样保留，见同目录 `LICENSE`）
- 拷贝日期：2026-12-04
- 拷贝方式：在干净克隆中 `git show v0.47.2:<path>`，逐文件写入本目录，未修改任何一行（见 `PATCH.md`）

选择 `v0.47.2` 而不是上游 `main` 的原因：上游 `v0.48.0` 起 `go.mod` 要求 Go 1.27，
本仓库工具链为 Go 1.26.5；`v0.47.2` 是同时满足「最新」与「可在 Go 1.26 构建」的 tag，
且它依赖 `google/go-github/v90`（`go 1.25.0`）。

## 拷贝清单

| 上游文件 | 本地路径 | 行数 | 用途 |
| --- | --- | --- | --- |
| `LICENSE` | `LICENSE` | 201 | Apache-2.0 许可证全文 |
| `githubapp/doc.go` | `githubapp/doc.go` | 23 | 包文档与版权头 |
| `githubapp/config.go` | `githubapp/config.go` | 67 | `Config` 类型（dispatcher 的默认构造器使用） |
| `githubapp/context.go` | `githubapp/context.go` | 79 | 日志上下文字段 |
| `githubapp/dispatcher.go` | `githubapp/dispatcher.go` | 288 | 签名校验、事件分发、响应回调、`SetResponder` |
| `githubapp/errors.go` | `githubapp/errors.go` | 110 | `ValidationError`、`HandlerPanicError`、错误计数 |
| `githubapp/scheduler.go` | `githubapp/scheduler.go` | 243 | `Scheduler`、`DefaultScheduler`（同步执行）、异步调度器 |

合计 810 行 Go 代码 + 许可证。

## 未拷贝的文件及原因

| 上游路径 | 不拷贝原因 |
| --- | --- |
| `githubapp/client_creator.go`、`installations.go`、`installations_caching.go`、`caching_client_creator.go` | P0 不需要 GitHub App JWT / installation token：issue 内容已在 webhook payload 内。后续需要向 GitHub 写回（评论、建 PR）时，按同样方式补拷。 |
| `githubapp/middleware.go`、`middleware_logging.go` | 控制面使用自己的 `log/slog` 与 chi 中间件，未使用上游中间件。 |
| `appconfig/`、`oauth2/`、`example/`、`godel/` | 非运行时最小集。 |

裁剪文件集合同时裁掉了这些依赖：`ghinstallation`、`githubv4`、`httpcache`、
`golang-lru`、`go-cache`、`yaml`、`scs`、`oauth2`。

## 引入的依赖（由已拷贝文件使用）

| 模块 | 版本 | 许可证 |
| --- | --- | --- |
| `github.com/google/go-github/v90` | v90.0.0 | BSD-3-Clause |
| `github.com/rs/zerolog` | v1.35.1 | MIT |
| `github.com/rcrowley/go-metrics` | v0.0.0-20250401214520-65e299d6c5c9 | BSD-2-Clause |

## 升级流程

1. 干净克隆上游，`git tag --sort=-v:refname`，选 `go.mod` 的 `go` 指令 ≤ 本仓库工具链的最新 tag。
2. 用 `git show <tag>:githubapp/<file>.go` 重放上表文件。
3. 按 `PATCH.md` 重放改动；`go build ./... && go test ./internal/githubwebhook`。
4. 更新本文件、`PATCH.md` 与根目录 `THIRD_PARTY.md`。
