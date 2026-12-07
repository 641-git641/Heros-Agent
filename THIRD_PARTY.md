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
| [jackc/pgx/v5](https://github.com/jackc/pgx) | PostgreSQL 驱动与连接池（投递账本） | `go.mod` | v5.13.0 | MIT |
| [pressly/goose/v3](https://github.com/pressly/goose) | SQL 迁移执行器，迁移文件嵌入 `cmd/migrate` | `go.mod` | v3.30.2 | MIT |
| [minio/minio-go/v7](https://github.com/minio/minio-go) | S3 兼容对象存储客户端（artifact 上传/预签名） | `go.mod` | v7.4.1 | Apache-2.0 |

> `sqlc` v1.31.1（MIT）仍是选型目标，但 P0.5 的查询量很小，当前用 pgx 显式 SQL；
> 补 sqlc 生成时按 `项目编码要求.md` §3 记录版本与生成命令。

## 容器镜像（compose/Dockerfile）

镜像版本在 `Dockerfile` / `compose.yaml` 中固定为 tag；生产部署前应改为 digest。

| 镜像 | 用途 | 版本 | 许可证 |
| --- | --- | --- | --- |
| [postgres](https://hub.docker.com/_/postgres) | 业务库与投递账本 | `16-alpine` | PostgreSQL License |
| [chrislusf/seaweedfs](https://hub.docker.com/r/chrislusf/seaweedfs) | S3 兼容对象存储（本地开发） | `4.56` | Apache-2.0 |
| [temporalio/server](https://hub.docker.com/r/temporalio/server) | Temporal Server 本地开发 | `1.32.2` | MIT |
| [temporalio/admin-tools](https://hub.docker.com/r/temporalio/admin-tools) | Temporal schema 初始化（`temporal-sql-tool`） | `1.32.2` | MIT |
| [temporalio/ui](https://hub.docker.com/r/temporalio/ui) | Temporal Web UI | `2.56.4` | MIT |
| [golang](https://hub.docker.com/_/golang) | 构建阶段 | `1.26.5-alpine` | Go BSD-3-Clause / Alpine 各组件 |
| [alpine](https://hub.docker.com/_/alpine) | 运行时基础镜像 | `3.22` | Alpine 各组件许可证 |

## 本地开发工具（不进入仓库、不参与构建）

| 项目 | 用途 | 版本 | 许可证 | 获取方式 |
| --- | --- | --- | --- | --- |
| [temporalio/cli](https://github.com/temporalio/cli) | 本地 Temporal 开发服务器 + Web UI + `temporal workflow` 调试命令 | v1.10.1 | MIT | 从 GitHub Releases 下载到 `bin/`（已 gitignore），校验和见 `docs/runbook.md` |

## 计划中（尚未引入）

完整选型、版本、许可证与集成边界见 [`docs/tech-selection.md`](./docs/tech-selection.md)。引入时按 [`项目编码要求.md`](./项目编码要求.md) §3 补 `third_party/` 记录，直接依赖写入 `go.mod` / Python lock。

已确认的排除项：MinIO Server 上游已归档（2026-04-24）、社区版 AGPL-3.0 且仅源码发布，不作为对象存储服务端基线；`minio/minio-go` 客户端（Apache-2.0）保留。对象存储服务端待定，SeaweedFS 首选。
