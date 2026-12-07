# Agent 组件技术选型

> 检索日期：2026-12-04。表中的版本是当天上游的最新稳定版；落地时按此 pin，升级需在 PR 中说明原因并回写本表。
> 分章方式对齐 [`项目编码要求.md`](../项目编码要求.md) §1 的复用优先级：**拷贝二开 → 直接依赖 → 容器化 CLI → 独立服务 → 胶水层**。
> 本文件只回答"选什么、边界在哪、为什么不用别的"，不写实现细节。

## 0. 结论速览

| 环节 | 选型 | 版本 | 许可证 | 复用方式 | 阶段 |
| --- | --- | --- | --- | --- | --- |
| GitHub 事件入口 / 签名校验 | `palantir/go-githubapp` | v0.47.2 (`29c95a1`) | Apache-2.0 | 拷贝最小代码集 | P0 ✅ |
| 工作流编排 | Temporal | CLI v1.10.1 / Server 1.32.2 / Go SDK v1.52.0 | MIT | 直接依赖 + 独立服务 | P0 ✅ |
| 业务库 | PostgreSQL + pgx + sqlc + goose | pgx v5.13.0 / sqlc v1.31.1 / goose v3.30.2 | MIT | 直接依赖 | P0.5 |
| 编码 agent | OpenHands Software Agent SDK + Agent Server | 1.66.0 | MIT | 直接依赖 + 数据面进程 | P1 |
| 代码评审 | Open Code Review（OCR） | v1.14.9 | Apache-2.0 | 容器化 CLI | P1 |
| 运维调查 | HolmesGPT | v0.49.0 | Apache-2.0 | 独立服务 + CLI adapter | P2 |
| 模型网关 | LiteLLM Proxy | v1.112.1 | MIT（`enterprise/` 除外） | 独立服务 | P1 |
| 可观测 | Langfuse（+ OpenTelemetry） | v4.94.0 | MIT core + EE | 独立服务，**延后引入** | P1.5 |
| 沙箱 | OpenHands `DockerWorkspace` → 后续 E2B Runtime | 镜像 pin digest / E2B 待定 | Apache-2.0 | 数据面持有 Docker | P1 / P2 |
| 对象存储 | 客户端 `minio-go`；服务端 **待定**（SeaweedFS 首选） | v7.4.1 / 4.56 | Apache-2.0 | 直接依赖 + 独立服务 | P0.5 |
| 策略门禁 | OPA（Rego） | v1.23.0 | Apache-2.0 | 直接依赖 | P1.5 |
| 人审 | Temporal signal + GitHub Review/Check + templ | templ v0.3.1118 | MIT | 胶水层 | P1 |
| 镜像与供应链 | Trivy / Syft / Grype / Cosign | 0.77.0 / 1.57.2 / 0.122.1 / 3.1.6 | Apache-2.0 | 容器化 CLI | P1.5 |

## 1. 分层与边界

```
GitHub ──webhook──> Go 控制面 (herosd)
                       │  Temporal StartWorkflow（去重、可靠接收）
                       ▼
                  Temporal Server ──task queue──> Go worker
                       │                          │ activity: 调度数据面
                       │                          ▼
                       │                 Python agent adapter（数据面进程）
                       │                   ├─ OpenHands Agent Server（Docker 沙箱）
                       │                   ├─ OCR CLI（容器）
                       │                   └─ HolmesGPT CLI/服务（只读）
                       ▼                          │
                PostgreSQL / S3 <──artifact URI────┘
```

三条硬边界（与 README 设计约束一致）：

1. **Go 不碰 agent loop、不碰 Docker socket**：所有 agent 运行由 Python adapter 持有。
2. **Python 不碰业务编排和 GitHub 写操作**：adapter 只接收任务、返回 artifact；评论/PR/合并由 Go 执行。
3. **Temporal payload 只传 ID 和 URI**：patch、trajectory、日志、评审报告都进 S3。

## 2. 拷贝二开

| 组件 | 承担的环节 | 复用方式 | 上游 / 版本 | 许可证 | 集成点 | 状态 | 否决的替代方案 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| go-githubapp | webhook 签名校验、事件分发、同步调度 | 拷贝 6 个文件 + LICENSE，上游零改动 | `palantir/go-githubapp` v0.47.2 `29c95a1` | Apache-2.0 | `third_party/go-githubapp/` → `internal/githubwebhook/` adapter | 已落地 | 直接依赖会引入 1.27 工具链与未使用的 App client；自研签名校验违反 `项目编码要求.md` §6 |

记录：`third_party/go-githubapp/ORIGIN.md` / `PATCH.md`。升级触发条件：Go 工具链升级到 1.27，或需要 GitHub App JWT/installation token 时（届时补拷 `client_creator.go`）。

**P1 预告：GitHub 写回认证**。P1 需要评论/建 PR，即需要 GitHub App JWT 与 installation token。继续用同一上游的 `client_creator.go` + `installations*.go`（同版本补拷并在 `PATCH.md` 记录），封装在 `internal/githubapp`；**禁止在业务代码里自写 JWT**（`项目编码要求.md` §6）。如果补拷成本高于直接依赖 `bradleyfalzon/ghinstallation/v2`（Apache-2.0，upstream 已使用），可以在 adapter 里直接依赖 ghinstallation。

## 3. 直接依赖（Go 库）

| 组件 | 承担的环节 | 复用方式 | 版本 | 许可证 | 集成点 | 状态 | 否决的替代方案 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| google/go-github | GitHub 事件类型、`ValidatePayload` | `go.mod` | v90.0.0 | BSD-3-Clause | `internal/githubwebhook` | 已落地 | 手写 payload 结构（易漂移） |
| temporalio/sdk-go | workflow / activity / client / testsuite | `go.mod` | v1.52.0 | MIT | `internal/workflow`、`internal/activity`、`internal/temporal` | 已落地 | 自研状态机（违反 `项目编码要求.md` §6） |
| go-chi/chi | HTTP 路由与中间件 | `go.mod` | v5.5.0 | MIT | `cmd/herosd` | 已落地 | net/http mux（生态不足） |
| jackc/pgx | PostgreSQL 驱动 | `go.mod` | v5.13.0 | MIT | `internal/store`（P0.5） | 计划 | database/sql + lib/pq（维护弱） |
| sqlc | 类型安全 SQL 代码生成 | CLI | v1.31.1 | MIT | `sqlc.yaml` | 计划 | 手写 DAO（易错） |
| pressly/goose | 迁移 | CLI / 库 | v3.30.2 | MIT（LICENSE 文件为准；GitHub API 报 NOASSERTION） | `migrations/` | 计划 | golang-migrate（也可，但 goose 更轻） |
| minio-go | S3 客户端（仅客户端） | `go.mod` | v7.4.1 | Apache-2.0 | `internal/artifact`（P0.5） | 计划 | AWS SDK v2（更重；S3 兼容端点仍需适配） |
| OPA Go SDK | 策略门禁 | `go.mod` | v1.23.0 | Apache-2.0 | `internal/policy`（P1.5） | 计划 | Cedar（生态/资料少）、自研 Rego 解释器（禁止） |
| a-h/templ + HTMX + Alpine | 管理台/审批页 | `go.mod` + 前端静态文件 | templ v0.3.1118 | MIT / BSD-2 / MIT | `web/`（P1） | 计划 | React/Next（引入 Node 构建链，收益不足） |

> 版本号统一写进 `go.mod` / `package.json`；CLI 类工具在 CI 或容器镜像里 pin digest。

## 4. 容器化 CLI

| 组件 | 承担的环节 | 复用方式 | 版本 | 许可证 | 集成点 | 状态 | 否决的替代方案 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Open Code Review（OCR） | PR diff 评审、全文件扫描 | 容器内执行 `ocr`，只读挂载仓库 | v1.14.9 | Apache-2.0 | `ocr review --from/--to --format json --output`；`ocr scan` | 计划 | PR-Agent（MIT，但更贴 GitHub 评论流、评审覆盖/定位不如 OCR）；CodeRabbit/Qodo（专有） |
| Trivy | 镜像/依赖漏洞扫描 | CLI | v0.77.0 | Apache-2.0 | CI + Temporal activity | 计划 | Grype 单独用（覆盖面互补，不是替代） |
| Syft | SBOM 生成 | CLI | v1.57.2 | Apache-2.0 | 产物 `sbom.json` 进 S3 | 计划 | Trivy SBOM（能力较弱） |
| Grype | SBOM/文件系统漏洞匹配 | CLI | v0.122.1 | Apache-2.0 | 与 Syft 串联 | 计划 | Trivy（二选一亦可，保留互补） |
| Cosign | 镜像签名/验签 | CLI | v3.1.6 | Apache-2.0 | 部署前验签 | 计划 | Notary v2（生态较新） |

OCR 要点：

- 输入是 git 仓库的 diff，输出 `--format json`，适配层归一化成 `ReviewReport` artifact；
- 评审阶段只读代码，**不写 GitHub**；Go 控制面拿到报告后按策略决定是否发评论；
- 模型走 LiteLLM（OpenAI 兼容端点），OCR 只配置 `provider/model`，不持有真实 provider key；
- 容器镜像 pin digest，挂载 `--network=none` 之外仅放行 LiteLLM 端点。

## 5. 独立服务

| 组件 | 承担的环节 | 复用方式 | 版本 | 许可证 | 集成点 | 状态 | 否决的替代方案 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Temporal | 编排、去重、重试、人审等待 | 独立服务 + Go SDK | CLI v1.10.1（内置 Server 1.32.2 / UI 2.56.4，仅 dev） | MIT | `127.0.0.1:7233`，UI `:8233`；prod 用 Postgres 持久化 | 已落地 | 自研队列/状态机（禁止） |
| PostgreSQL | 业务库、审批/审计、投递账本 | 独立服务 | 16+ | PostgreSQL License | `internal/store` | P0.5 | 只用 Temporal 历史（无法做永久去重/审计） |
| LiteLLM Proxy | 模型统一入口：虚拟 key、预算、限流、fallback、花费追踪 | 独立服务（Docker） | v1.112.1 | MIT core（`litellm/enterprise/` 为商业许可，不拷贝） | `:4000`，OpenAI 兼容；OpenHands/OCR 的 `base_url` | P1 | 直连 provider（密钥扩散、无预算）；Langfuse AI Gateway（beta） |
| Langfuse | agent trace / 成本 / 评测 | 独立服务 | v4.94.0 | MIT core + `ee/` 企业许可 | OTel / SDK；依赖 Postgres + Redis + ClickHouse + S3 | **延后到 P1.5** | 先上 OTel Collector + trace 日志；Phoenix/Jaeger 只覆盖部分场景 |
| HolmesGPT | 线上故障调查（只读） | 独立服务/CLI + adapter | v0.49.0 | Apache-2.0 | 只读 kubeconfig / 数据源凭据；输出报告 artifact | P2 | k8sgpt（Apache-2.0，但调查能力窄）；自研（禁止） |
| S3 服务端 | 大对象存储 | 独立服务 | **待定** | 待定 | S3 API（`minio-go` 客户端） | P0.5 | 见 §5.1 |

### 5.1 对象存储：MinIO Server 必须换掉

2026-12-04 核查结论：

- `minio/minio` 已 **archived（2026-04-24）**，README 明确 "NO LONGER MAINTAINED"；
- 社区版 **AGPL-3.0**，且 **只发源码、不再提供社区版二进制**；
- `min.io` 官方替代是 AIStor Free / Enterprise，属**专有许可**，不是开源；
- **客户端 `minio/minio-go` v7.4.1 仍是 Apache-2.0、仍在维护**（2026-12-03 有提交），可以保留。

因此：

| 方案 | 许可证 | 结论 |
| --- | --- | --- |
| **SeaweedFS 4.56** | Apache-2.0 | **首选**：`weed mini` 单节点即出 S3 端点 `:8333`，有 Helm/Operator/CSI，S3 兼容性 CI 覆盖广 |
| RustFS 1.0.7 | Apache-2.0 | 备选：Rust、活跃，但 1.0 生态年轻，生产前需做 S3 兼容性与故障演练 |
| Ceph RGW | LGPL-2.1 | 可选：成熟但运维重，作为独立服务使用（不拷贝代码） |
| 外部 S3（AWS/Cloudflare R2/B2 等） | 商业 | 早期最省事，但增加外部依赖 |
| MinIO Server / AIStor | AGPL-3.0 / 专有 | **不采用**（归档 + 许可证红线） |

设计上保持 **S3 API + 可替换服务端**：`internal/artifact` 只依赖 `minio-go` 接口，切换服务端不改业务代码；上生产前用目标服务端跑一遍 S3 兼容性测试（presign、分片上传、版本/保留）。

### 5.2 E2B（P2 再评估）

- 仓库已重命名为 **`e2b-dev/runtime`**（原 `e2b-dev/infra`；Apache-2.0，Firecracker microVM，需 KVM）；
- 自托管复杂度高（节点编排、快照、网络），P1 用 OpenHands Docker 沙箱即可；
- 只有在"多租户 + 不可信代码 + 高频短任务"成为瓶颈时再引入，届时单独做 PoC。

## 6. 数据面进程内：OpenHands

**选型**：`OpenHands/software-agent-sdk`（MIT），PyPI 包 `openhands-sdk` / `openhands-tools` / `openhands-workspace` / `openhands-agent-server`，版本 **1.66.0**，Python **≥3.12**。

**接入边界**（关键）：

- Go 控制面只调用 Python **adapter**（HTTP/gRPC 均可，建议内部 HTTP + JSON）；
- adapter 内部用 SDK 的 `DockerWorkspace(server_image=..., host_port=...)` 为每个任务启动一个**独立沙箱容器**（容器内运行 Agent Server，HTTP/WS）；
- 容器镜像 `ghcr.io/openhands/agent-server:<tag>` 必须 **pin digest**，并做 SBOM/漏洞扫描；
- Agent Server 认证：`OH_SESSION_API_KEYS_*` + `X-Session-API-Key`；`OH_SECRET_KEY` 加密落库的 provider key，保持稳定；
- LLM 走 LiteLLM：`LLM(base_url=http://litellm:4000, model="provider/model", api_key=<virtual key>)`；
- 产物：`git diff` → patch；事件流 → trajectory；bash 事件/日志 → log；adapter 上传 S3 并返回 URI。

**为什么不用**：

| 候选 | 不用的原因 |
| --- | --- |
| `OpenHands/OpenHands`（Agent Canvas，v1.48.0） | 面向人的控制台/UI，不是 headless 运行时；引入它等于引入一套额外产品面 |
| 进程内直接 import SDK（在 Go 里） | 语言不匹配；且破坏"Go 不碰 agent loop"的边界 |
| Claude Code / Codex / ACP 后端 | 专有、模型锁定；可作为 P2 的 ACP 可选后端，但不作为基线 |
| 自研 agent loop | 违反 `项目编码要求.md` §6（禁止自己实现已有成熟实现） |

**风险与对策**：

- SDK 1.x API 仍会演进 → adapter 层做契约测试，升级只改 adapter；
- 沙箱逃逸/资源耗尽 → 非 root、无 privileged、CPU/内存/pids 限制、只读根文件系统、工作区独占、egress allowlist；
- Docker Desktop 未启动时无法跑沙箱 → 已写入 `docs/runbook.md` §0 环境要求；P1 沙箱阶段必须先启动 Docker Desktop/WSL2；
- 成本失控 → LiteLLM 预算 + Temporal 侧 wall-clock/token 上限，超限终止并产出失败 artifact。

## 7. 胶水层（允许从零写，均 < 200 行）

| 模块 | 职责 | 为什么没有复用 | 规模 |
| --- | --- | --- | --- |
| `IssueOpenedWorkflow` + `RecordIssue` | 事件 → workflow → 固定结果 | Temporal 示例/业务特有 | ≈100 行 ✅ |
| 沙箱调度 activity | 调 adapter、心跳、超时、取消、artifact 上传 | 与我们的 Temporal/存储契约绑定 | < 200 行 |
| 人审 | Temporal signal + await + GitHub Review/Check | 没有开源实现覆盖"我们自己的审批流" | < 200 行 |
| artifact uploader | 计算 sha256、S3 分片上传、返回 URI | 胶水 | < 150 行 |
| 策略调用 | 输入任务/产物，调用 OPA decision | 胶水 | < 100 行 |

超过 200 行必须停下来说明"为什么不能复用"（`项目编码要求.md` §5）。

## 8. 跨组件契约

### 8.1 任务与结果

```json
// TaskEnvelope（Go → Python adapter）
{
  "taskId": "uuid",
  "deliveryId": "github-delivery-uuid",
  "kind": "issue.coding | pr.review | incident.investigate",
  "repo": {"fullName": "acme/demo", "cloneUrl": "...", "baseSha": "...", "headSha": "..."},
  "instruction": "issue 正文（不可信输入）",
  "agentProfile": "coding/default@2026-12",
  "budget": {"maxTokens": 200000, "maxWallSeconds": 2700, "maxCostUsd": 3.0},
  "toolPolicy": "readonly|patch-only|full",
  "artifactPrefix": "s3://heros-artifacts/acme/demo/<taskId>/",
  "trace": {"traceparent": "...", "workflowId": "..."}
}
```

```json
// AgentResult（Python adapter → Go）
{
  "status": "succeeded | failed | cancelled",
  "summary": "一句话结果",
  "artifacts": {
    "patch": "s3://.../patch.diff",
    "trajectory": "s3://.../trajectory.jsonl",
    "log": "s3://.../run.log",
    "report": "s3://.../review.json"
  },
  "usage": {"model": "anthropic/...", "tokens": 12345, "costUsd": 0.42},
  "agent": {"name": "openhands", "version": "1.66.0", "imageDigest": "sha256:..."},
  "checksums": {"patch": "sha256:..."},
  "error": null
}
```

### 8.2 硬约束

| 约束 | 规则 |
| --- | --- |
| Temporal payload | ≤ 2 MB；只传 ID/URI/摘要，不传 patch、日志、trajectory |
| 去重 | workflow ID 由 `X-GitHub-Delivery` 派生（P0 已实现）；P0.5 增加 `github_delivery` 唯一约束的 Postgres 账本，覆盖 24h 保留窗口之外 |
| 超时/心跳 | coding：StartToClose 45min、heartbeat 30s；review：15min；ops：10min。心跳失败按基础设施错误重试 |
| 重试 | Temporal 只重试基础设施错误；agent 业务失败不重试，产出失败 artifact 交给人 |
| 取消 | 工作流取消 → activity 取消 → adapter → 杀沙箱容器；artifact 标记 `cancelled` |
| 密钥 | provider key 只在 LiteLLM；GitHub 写权限只在 Go 控制面；HolmesGPT 只给只读 kubeconfig；Temporal payload 不含任何密钥 |
| 追踪 | W3C `traceparent` 贯穿 Go → adapter → agent；trace metadata 带 `workflow_id` / `task_id` / `delivery_id` |
| 不可信输入 | issue/PR 正文、日志、网页内容只作为数据；工具白名单；不把 token 拼进 prompt；沙箱 egress 白名单 |

## 9. 与现有基线的差异

| # | 基线原文 | 本次核查 | 处理 |
| --- | --- | --- | --- |
| 1 | 对象存储 `minio/minio-go` Apache-2.0 直接依赖 | 客户端判断正确；但 README 把 MinIO Server 当基础设施 | 客户端保留；**Server 待定（SeaweedFS 首选）**，见 §5.1；README 措辞改为"S3 兼容对象存储" |
| 2 | 编码 agent `OpenHands SDK` | 已拆成 `OpenHands/software-agent-sdk`；`OpenHands/OpenHands` 变为 Agent Canvas | 明确选 SDK + Agent Server，不用 Canvas；补版本 1.66.0 |
| 3 | 可观测 Langfuse | v4 自托管需要 Postgres + Redis + ClickHouse + S3 | 保持选型，**延后到 P1.5**；过渡期只上 OTel |
| 4 | 沙箱 `Docker (OpenHands Workspace)，后续 E2B` | E2B 仓库指向 `e2b-dev/runtime`（Apache-2.0, Firecracker, 需 KVM） | P1 用 DockerWorkspace；E2B 放到 P2 重新评估 |
| 5 | （未记录） | 本机 Docker Desktop 未运行 | 已写入 `docs/runbook.md` §0 环境要求（P0 不需要 Docker，P1 沙箱需要） |

`项目编码要求.md` §2 对象存储行已同步：拆成"客户端（保留）"与"服务端（待定）"，并加修订记录。

### 8.3 工具协议（MCP）

- **P0/P1 不默认启用 MCP**：OpenHands 与 HolmesGPT 都支持 MCP，但 MCP 工具会把"不可信输入 → 高权限动作"的链路放大。
- P1 只给固定的 toolset（bash、文件读写、git diff），工具白名单写进 `agentProfile`。
- 需要外部系统（GitHub、k8s、日志）时，由 **adapter 侧**统一接入，凭证留在 adapter；MCP 只在 P2 引入，并经过一个集中网关做 allowlist/审计。
- 任何"写操作"类 MCP（建 PR、改 k8s、发消息）在 P1 一律禁用；写操作只由 Go 控制面执行。

## 10. 分阶段落地

| 阶段 | 范围 | 完成标志 |
| --- | --- | --- |
| **P0** ✅ | issue webhook → Temporal → 固定结果 activity；去重；可靠接收 | 已完成，见 `docs/runbook.md` §8 |
| **P0.5** | Postgres 投递账本；S3 兼容存储（`weed mini` 或外部 S3）；artifact envelope + uploader；Python adapter 骨架（不接 agent） | 同一 delivery 超过保留期仍不重复；能上传/读取一个 artifact；adapter 健康检查可达 |
| **P1** | 前置：Docker Desktop/WSL2 可用。OpenHands 编码 MVP（issue → 沙箱 → patch）；OCR 评审；人工审批；LiteLLM；GitHub 写回（评论/PR） | 测试仓库 issue 自动产出 patch + 评审报告；人审通过后才开 PR；全程可取消、可审计 |
| **P1.5** | OPA 策略门禁；Trivy/Syft/Grype/Cosign；Langfuse；成本看板 | 不合规产物无法合并/部署；每个 task 有 trace 和成本记录 |
| **P2** | HolmesGPT 故障调查闭环；E2B/K8s+gVisor 沙箱；多租户 | on-call 输入告警 → 产出根因报告 artifact；沙箱可横向扩展 |

## 11. 待拍板

1. **S3 服务端**：SeaweedFS（推荐）/ RustFS / 外部 S3 / MinIO + 法务确认（AGPL，且已归档）。建议 P0.5 先用 `weed mini` 验证，生产再定。
2. **Langfuse**：自托管（4 个依赖）还是先用 Cloud/延后？当前建议 P1.5 自托管。
3. **模型组合与预算**：LiteLLM 接哪些 provider、每个 agent 的 token/金额上限。
4. **沙箱 P2 路线**：E2B Runtime（需 KVM）还是 Kubernetes Job + gVisor。
5. **GitHub 写回**：P1 需要 GitHub App 的 Issues 写权限、PR 创建权限和 installation token 管理；是否现在就准备第二个测试 App。
6. **规则文件入库**：`AGENTS.md`、`项目编码要求.md` 目前仍是 untracked；`项目编码要求(必读)(不推远端).md` 按文件名应保持本地。

## 附录 A：复用评估摘要（按 `项目编码要求.md` 模板）

| 候选 | 需求覆盖率 | 许可证 | 近 6 个月活跃度 | 不直接依赖/不拷贝的原因 | 维护成本 |
| --- | --- | --- | --- | --- | --- |
| OpenHands SDK 1.66.0 | 编码 agent 90%+（沙箱、工具、轨迹） | MIT | 高（日更） | 直接依赖 Python 包；Go 侧只保留 adapter | 中：SDK 1.x 演进，adapter 隔离 |
| OCR 1.14.9 | 评审 80%+（diff/全文件、定位、JSON） | Apache-2.0 | 高（日更） | 容器化 CLI 调用，不拷源码 | 低：CLI 契约稳定 |
| HolmesGPT 0.49.0 | 故障调查 80%+（数据源、只读） | Apache-2.0 | 高 | 独立服务/CLI；不拷源码 | 中：数据源凭据与 RBAC |
| LiteLLM 1.112.1 | 模型网关 90%+ | MIT core | 高 | 独立部署 | 低：标准 OpenAI 兼容 |
| Langfuse 4.94.0 | trace/成本/评测 90%+ | MIT core | 高 | 独立部署；EE 不拷贝 | 中高：ClickHouse/Redis/S3 运维 |
| SeaweedFS 4.56 | S3 对象存储 85%+ | Apache-2.0 | 高 | 独立服务 | 中：S3 兼容性测试 |

## 附录 B：升级触发条件

| 组件 | 触发重新评估的条件 |
| --- | --- |
| go-githubapp | Go 1.27 工具链；需要 App JWT/installation token；上游 v0.48+ |
| OpenHands SDK | 2.0 / Agent Server 协议变更；Python 版本要求变化 |
| OCR | 发布 server/API 模式，可去掉容器 CLI；许可变更 |
| HolmesGPT | 进入 CNCF incubating；提供稳定 HTTP API |
| LiteLLM | `enterprise/` 边界变化；代理许可证变更 |
| Langfuse | 自托管依赖简化；EE 功能成为必需 |
| SeaweedFS / RustFS | S3 兼容性缺口影响 artifact 语义（版本/保留/分片） |
| E2B Runtime | 自托管 PoC 通过；KVM 可用 |
