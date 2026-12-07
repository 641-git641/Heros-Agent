# Hero-Agent

自托管的多智能体研发工作台：从 GitHub issue 到 PR、评审、CI/CD、镜像审核和线上运维的全链路自动化。

## 架构

- **控制面（Go）**：GitHub App 接入、Temporal 编排、配置/审批/审计、策略门禁
- **数据面（Python）**：编码（OpenHands）、评审（Open Code Review）、运维调查（HolmesGPT）
- **基础设施**：PostgreSQL、Temporal、S3 兼容对象存储（SeaweedFS / 外部 S3）、LiteLLM、Langfuse

## 设计约束

1. Agent 只产出 artifact（patch、报告、trajectory），合并、部署、回滚由确定性系统执行。
2. 大对象进 S3 兼容对象存储，Temporal payload 只传 ID 和 URI。
3. Go 控制面不碰 agent loop 和 docker socket，Python 数据面不碰业务编排和 GitHub 写操作。
4. 不可信输入（issue 正文、PR 评论、日志）不进入高权限上下文。

## 状态

P0 已完成：**GitHub issue webhook → Go 控制面 → Temporal workflow → worker → UI 可见结果**。
P0.5 已完成并通过环境验收：**Postgres 投递账本 → S3 artifact → Go echo adapter → workflow 串通**；
compose 全栈、Postgres/S3 集成测试、账本去重 E2E 均已验证。

已实现：

- `POST /webhooks/github`：复用 `palantir/go-githubapp`（最小代码集拷贝，见 `third_party/`）
  完成签名校验与事件分发；
- `issues.opened` 转成 Temporal workflow，worker 调 Go adapter（P0.5 为 echo）；
- 用 `X-GitHub-Delivery` 派生 workflow ID，Temporal 双策略去重 + Postgres
  `github_deliveries` 永久账本（覆盖保留期外重放）；
- 只有 Temporal 接受 workflow 之后才向 GitHub 返回成功；Temporal 不可用返回 5xx 触发重试；
- S3 兼容 artifact 存储（minio-go + SeaweedFS），预签名上传，Temporal 只传 URI；
- Dockerfile / compose.yaml：多阶段构建、非 root、健康检查、只读文件系统。

下一步：P1 接 OpenHands 编码、OCR 评审、人审与 GitHub 写回。各 agent 组件的选型、版本与边界见
[`docs/tech-selection.md`](./docs/tech-selection.md)；阶段计划与实施记录见
[`人工复审纪要.md`](./人工复审纪要.md)。

## 快速开始

完整步骤（含 Temporal 开发服务器安装、两条验收场景、真实 GitHub App 接入）见
[`docs/runbook.md`](./docs/runbook.md)。

```bash
# 终端 A：Temporal 开发服务器（无需 Docker）
./bin/temporal.exe server start-dev --db-filename ./.temporal/dev.db

# 终端 B：worker
go run ./cmd/worker

# 终端 C：控制面
cp .env.example .env && set -a && source .env && set +a
go run ./cmd/herosd

# 发一条带签名的 issues.opened
go run ./scripts/send-webhook -delivery 11111111-1111-1111-1111-111111111111
```

然后打开 <http://localhost:8233>，查看 workflow `gh-issues-opened-11111111-1111-1111-1111-111111111111`。

P0.5 起需要 Postgres、SeaweedFS 和 adapter。Docker 可用时：

```bash
cp .env.compose.example .env
docker compose up --build -d
curl -i http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8090/healthz
```

完整步骤（含本机二进制方式、账本/S3 验收）见 [`docs/runbook.md`](./docs/runbook.md) §9。

## 目录

```
cmd/herosd/            控制面 HTTP 服务（/healthz, /readyz, /webhooks/github）
cmd/worker/            Temporal worker
cmd/agentd/            数据面 adapter（P0.5 echo，P1 OpenHands/OCR）
cmd/migrate/           Postgres 迁移（goose，迁移文件嵌入二进制）
cmd/s3init/            artifact bucket 初始化
internal/config/       环境变量配置
internal/githubwebhook/ go-githubapp 适配层：签名校验后的 issue 事件 → workflow
internal/task/         共享数据契约、workflow ID 派生与校验
internal/workflow/     Temporal workflow 定义
internal/activity/     Temporal activity 实现
internal/temporal/     Temporal client 与 IssueStarter 适配器
internal/store/        Postgres 投递账本（pgx）
internal/artifact/     S3 artifact 存储与预签名（minio-go）
internal/agentruntime/ adapter 异步任务服务与 echo runtime
internal/agentclient/  worker → adapter HTTP 客户端
migrations/            goose SQL 迁移
deploy/                本地 compose 的 Postgres/Temporal/SeaweedFS 初始化配置
scripts/send-webhook/  带签名的 webhook 冒烟/验收脚本
third_party/           拷贝二开的第三方代码（含 ORIGIN.md / PATCH.md）
compose.yaml           本地 Postgres/SeaweedFS/Temporal/adapter/worker/control plane
Dockerfile             多阶段、非 root、健康检查的 Go 镜像
docs/runbook.md        启动、验收与排障手册（P0 + P0.5）
docs/tech-selection.md 各 agent 组件选型、复用方式与边界
人工复审纪要.md         给人类复审者的阶段计划与实施记录（agent 不作为上下文）
```

第三方复用记录见 [`THIRD_PARTY.md`](./THIRD_PARTY.md)；编码约定见 [`项目编码要求.md`](./项目编码要求.md)。
