# THIRD_PARTY

本索引记录 Hero-Agent 复用/拷贝的第三方代码。新增依赖或拷贝代码必须更新本文件。

对照 [`项目编码要求.md`](./项目编码要求.md)：

- **直接依赖**：通过 `go.mod` / `package.json` / 镜像引入，记录版本与许可证。
- **拷贝二开**：放在 `third_party/<project>/`，必须有 `ORIGIN.md`（来源、固定 commit、许可证、文件清单、拷贝日期）与 `PATCH.md`（每处改动）。

## 拷贝二开

| 项目 | 用途 | 位置 | 版本 / commit | 许可证 | 备注 |
| --- | --- | --- | --- | --- | --- |
| [palantir/go-githubapp](https://github.com/palantir/go-githubapp) | GitHub webhook 签名校验、事件分发（同步调度） | `third_party/go-githubapp/` | `v0.47.2` / `29c95a112eafd2080c069121711cf36f00e993c0` | Apache-2.0 | 仅拷贝 `githubapp/{doc,config,context,dispatcher,errors,scheduler}.go` + `LICENSE`；无代码改动，见 `ORIGIN.md` / `PATCH.md` |

## 直接依赖

| 项目 | 用途 | 引入位置 | 版本 | 许可证 |
| --- | --- | --- | --- | --- |
| [google/go-github/v90](https://github.com/google/go-github) | GitHub 事件类型、`ValidatePayload` 签名校验 | `go.mod` | v90.0.0 | BSD-3-Clause |
| [temporalio/sdk-go](https://github.com/temporalio/sdk-go) | 工作流编排 SDK（client / worker / workflow / activity / testsuite） | `go.mod` | v1.52.0 | MIT |
| [go-chi/chi/v5](https://github.com/go-chi/chi) | 控制面 HTTP 路由与中间件 | `go.mod` | v5.5.0 | MIT |
| [rs/zerolog](https://github.com/rs/zerolog) | go-githubapp 拷贝代码使用的结构化日志 | `go.mod` | v1.35.1 | MIT |
| [rcrowley/go-metrics](https://github.com/rcrowley/go-metrics) | go-githubapp 拷贝代码使用的指标接口 | `go.mod` | v0.0.0-20250401214520-65e299d6c5c9 | BSD-2-Clause |

## 本地开发工具（不进入仓库、不参与构建）

| 项目 | 用途 | 版本 | 许可证 | 获取方式 |
| --- | --- | --- | --- | --- |
| [temporalio/cli](https://github.com/temporalio/cli) | 本地 Temporal 开发服务器 + Web UI + `temporal workflow` 调试命令 | v1.10.1 | MIT | 从 GitHub Releases 下载到 `bin/`（已 gitignore），校验和见 `docs/runbook.md` |

## 计划中（尚未引入）

完整选型、版本、许可证与集成边界见 [`docs/tech-selection.md`](./docs/tech-selection.md)。引入时按 [`项目编码要求.md`](./项目编码要求.md) §3 补 `third_party/` 记录，直接依赖写入 `go.mod` / Python lock。

已确认的排除项：MinIO Server 上游已归档（2026-04-24）、社区版 AGPL-3.0 且仅源码发布，不作为对象存储服务端基线；`minio/minio-go` 客户端（Apache-2.0）保留。对象存储服务端待定，SeaweedFS 首选。
