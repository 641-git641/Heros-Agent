# P0 / P0.5 启动与验收手册：GitHub Issue → Go 控制面 → Temporal → adapter

本文覆盖 P0 最小闭环：**GitHub issue webhook → Go 控制面 → Temporal workflow → worker 执行 activity → Temporal UI 可见结果**，
以及 P0.5 地基：**Postgres 投递账本 + S3 产物存储 + Go echo adapter**。
P0 验收两条硬约束：

- **防重复**：用 `X-GitHub-Delivery` 派生稳定 workflow ID，`REJECT_DUPLICATE` + `FAIL` 双策略拒绝重复执行。
- **可靠接收**：只在 Temporal 接受 workflow 之后才向 GitHub 返回成功；Temporal 不可用时返回 5xx，让 GitHub 重试。

## 0. 环境要求

| 依赖 | 版本 | 说明 |
| --- | --- | --- |
| Go | ≥ 1.26 | `go version` 确认；本仓库 `go.mod` 为 1.26.5 |
| Temporal CLI | v1.10.1 | 提供 `temporal server start-dev`（内含 Web UI，无需 Docker） |
| curl | 任意 | 冒烟测试；Windows 上 Git Bash 自带 |
| Docker Desktop + WSL2 | 任意 | P0 不需要；P0.5 的 compose 方式需要，本机当前未启动 |
| PostgreSQL | 16+ | P0 不需要；P0.5 的投递账本需要 |
| SeaweedFS | 4.56 | P0 不需要；P0.5 的 artifact 验收需要 |

模块代理默认使用 `GOPROXY=https://goproxy.cn,direct`（本机已配置）。`proxy.golang.org` 在部分网络不可达。

### 安装 Temporal CLI（v1.10.1）

`bin/` 已在 `.gitignore` 中，**不要提交二进制**。

```bash
# Windows (Git Bash)
mkdir -p bin
curl -L -o /tmp/temporal_cli.zip \
  https://github.com/temporalio/cli/releases/download/v1.10.1/temporal_cli_1.10.1_windows_amd64.zip
# 校验和（来自官方 checksums.txt）
sha256sum /tmp/temporal_cli.zip
# 期望：5069cdb76569914305ed7c90e1c8406cd27bcb6c2a822fce201a488c34ab074f
unzip -o /tmp/temporal_cli.zip -d bin
./bin/temporal.exe --version
```

Linux/macOS 下载 `temporal_cli_1.10.1_linux_amd64.tar.gz` / `temporal_cli_1.10.1_darwin_arm64.tar.gz`，
解压后把 `temporal` 放进 `bin/` 即可。

## 1. 启动本地环境（三个终端）

### 终端 A：Temporal 开发服务器

```bash
mkdir -p .temporal        # dev.db 所在目录
./bin/temporal.exe server start-dev \
  --db-filename ./.temporal/dev.db \
  --ui-port 8233
```

- `.temporal/` 已 gitignore；使用文件数据库而不是内存库，**重启后历史仍在**（完成后的重放验收依赖历史）。
- Web UI：<http://localhost:8233>
- gRPC / frontend：`127.0.0.1:7233`
- 开发服务器默认 namespace：`default`

> 不使用 Docker：`temporal server start-dev` 是单二进制，自带 SQLite 和 UI。

### 终端 B：Temporal worker

```bash
cd <repo>
export TEMPORAL_ADDRESS=127.0.0.1:7233
export TEMPORAL_NAMESPACE=default
export HERO_TASK_QUEUE=heros-control
go run ./cmd/worker
```

启动后日志：`worker polling temporal=127.0.0.1:7233 namespace=default taskQueue=heros-control`。

### 终端 C：控制面 HTTP 服务

```bash
cd <repo>
set -a && source .env && set +a          # 或手动 export
go run ./cmd/herosd
```

`.env.example` 内容（本地开发值，生产必须在 GitHub App 中重新生成）：

```bash
HERO_HTTP_ADDR=:8080
GITHUB_APP_WEBHOOK_SECRET=local-dev-secret
TEMPORAL_ADDRESS=127.0.0.1:7233
TEMPORAL_NAMESPACE=default
HERO_TASK_QUEUE=heros-control
HERO_WEBHOOK_START_TIMEOUT=5s
```

健康检查：

```bash
curl -i http://127.0.0.1:8080/healthz   # 200 ok
curl -i http://127.0.0.1:8080/readyz    # 200 ok（2s 内探测 Temporal health）
```

## 2. 本地冒烟：发一条 issues.opened

控制面按 GitHub 的格式校验 `X-Hub-Signature-256`，因此用仓库自带脚本构造带签名的请求：

```bash
export GITHUB_APP_WEBHOOK_SECRET=local-dev-secret
export DELIVERY=11111111-1111-1111-1111-111111111111

go run ./scripts/send-webhook \
  -delivery "$DELIVERY" -repo acme/demo -number 1 -title "P0 smoke test"
```

期望输出：

```
delivery=11111111-1111-1111-1111-111111111111
status=202
body={"status":"started","deliveryId":"11111111-1111-1111-1111-111111111111","workflowId":"gh-issues-opened-11111111-1111-1111-1111-111111111111","runId":"..."}
```

在 <http://localhost:8233> 打开 workflow `gh-issues-opened-11111111-1111-1111-1111-111111111111`：

- Status：**Completed**
- 事件历史：`WorkflowExecutionStarted` → `ActivityTaskScheduled(RecordIssue)` → `ActivityTaskCompleted`
- Result（固定结果）：

```json
{
  "status": "recorded",
  "repository": "acme/demo",
  "issueNumber": 1,
  "summary": "Recorded issue acme/demo#1 \"P0 smoke test\"",
  "recordedAt": "2026-12-04T12:00:00Z"
}
```

命令行等价检查：

```bash
./bin/temporal.exe workflow describe --address 127.0.0.1:7233 -w "gh-issues-opened-$DELIVERY"
./bin/temporal.exe workflow result   --address 127.0.0.1:7233 -w "gh-issues-opened-$DELIVERY"
./bin/temporal.exe workflow show     --address 127.0.0.1:7233 -w "gh-issues-opened-$DELIVERY"
```

> 本机 CLI 的 `localhost` 可能优先解析到 IPv6 而连不上 frontend，所有 `temporal` 子命令统一显式传
> `--address 127.0.0.1:7233`（Go SDK 默认配置已经是 `127.0.0.1:7233`，不受影响）。

## 3. 验收：防重复（运行中 + 完成后）

### 3.1 运行中重放

1. 在终端 B 停掉 worker（Ctrl-C），让 workflow 保持 `Running`。
2. 连发两次同一个 delivery：

```bash
go run ./scripts/send-webhook -delivery "$DELIVERY"
go run ./scripts/send-webhook -delivery "$DELIVERY"
```

期望：第一次 `202 {"status":"started",...}`，第二次 `200 {"status":"duplicate",...}`。
第二次不会产生新的 workflow run。

3. 重新启动 worker，workflow 完成。
4. 确认只有一个 execution：

```bash
./bin/temporal.exe workflow count --address 127.0.0.1:7233 -q "WorkflowId = 'gh-issues-opened-$DELIVERY'"
# 期望：1
```

### 3.2 完成后重放

workflow 已 `Completed` 后再次重放同一 delivery：

```bash
go run ./scripts/send-webhook -delivery "$DELIVERY"
```

期望：`200 {"status":"duplicate",...}`，Temporal 不新建 run，`workflow count` 仍为 1。

实现方式（`internal/temporal/client.go`）：

| 策略 | 覆盖场景 |
| --- | --- |
| `WorkflowIDReusePolicy = REJECT_DUPLICATE` | workflow 已**关闭**（完成/失败/终止），且历史仍在保留窗口内 |
| `WorkflowIDConflictPolicy = FAIL` | workflow 仍**运行中** |
| `WorkflowExecutionErrorWhenAlreadyStarted = true` | 让 Go SDK 把服务端的「已存在」错误返回给调用方；否则 SDK 会静默附着到旧 run 并表现为「启动成功」 |

> **保留窗口注意**：Temporal 只在 namespace 的保留期（dev server 默认 24h）内保留关闭的
> workflow。超出保留期后，同一 workflow ID 可能被再次接受。P0 接受这个边界；
> P0.5 增加 PostgreSQL 投递账本（`github_delivery_id` 唯一键）做永久去重。
> 查看保留期（本机 CLI 的 `localhost` 可能优先解析到 IPv6，统一显式传 `--address 127.0.0.1:7233`）：`./bin/temporal.exe operator namespace describe --address 127.0.0.1:7233 -n default`。

## 4. 验收：可靠接收

| 场景 | 操作 | 期望 |
| --- | --- | --- |
| 正常接收 | 发一条新 delivery | Temporal 接受后才返回 `202`；UI 中出现 workflow |
| Temporal 不可用 | 停掉终端 A，再发一条新 delivery | `500`（GitHub 会重试），**不会**出现「200 已接收但无 workflow」 |
| 恢复后重试 | 重启 Temporal，用**同一** delivery 重发 | `202`/`200` 成功，恰好一个 workflow |
| 签名错误 | `go run ./scripts/send-webhook -bad-signature` | `400`，不创建 workflow |
| 缺少签名 | 去掉 `X-Hub-Signature-256` 直接 POST | `400`，不创建 workflow |

> `GITHUB_APP_WEBHOOK_SECRET` 缺失时控制面拒绝启动（fail closed），不会接受未签名事件。

## 5. 验收：测试

```bash
go test ./...
```

覆盖：

- `internal/task`：workflow ID 由 delivery 派生、空/非法 delivery 拒绝；
- `internal/githubwebhook`：签名错误 400、缺 delivery 400、`issues.opened` 启动、
  非 `opened` action 忽略、重复投递 200、Temporal 失败 500、未知事件 202；
- `internal/workflow`：workflow 调用 `RecordIssue` 并返回固定结果；
- `internal/config`：默认值与 fail-closed 校验。

另有一个真实 Temporal 的去重集成测试（默认跳过）：

```bash
# 需要终端 A 的 dev server 正在运行
HERO_TEST_TEMPORAL_ADDRESS=127.0.0.1:7233 go test ./internal/temporal -run TestIssueStarterDedup -v
```

它按顺序验证：首次启动成功 → 运行中重放被判重 → workflow 完成 → 完成后重放被判重 → 新 delivery 正常启动。

## 6. 接入真实 GitHub App（可选，不阻塞 P0 验收）

P0 验收以「带签名重放」为准。要接真实仓库：

1. GitHub → Settings → Developer settings → GitHub Apps → New GitHub App。
2. Webhook URL 先填 <https://smee.io/> 给出的频道地址（本机无公网入口时），
   Webhook secret 与 `GITHUB_APP_WEBHOOK_SECRET` 保持一致。
3. Permissions：Repository → Issues: **Read-only**；Subscribe to events：**Issues**。
4. Install App 到测试仓库。
5. 本机转发到控制面：

```bash
npx smee-client --url https://smee.io/<channel> \
  --target http://127.0.0.1:8080/webhooks/github
```

6. 在测试仓库新建 issue，Temporal UI 出现 `gh-issues-opened-<delivery-id>` 且 Completed。

> 本阶段不需要 GitHub App 私钥 / installation token：issue 内容全部来自 webhook payload，
> 控制面暂不写回 GitHub。私有 key、App ID 在需要评论/建 PR 的下一阶段接入。

## 7. 故障排查

| 现象 | 排查 |
| --- | --- |
| `401/404` 启动失败 | `GITHUB_APP_WEBHOOK_SECRET` 未设置；控制面会直接退出并打印错误 |
| webhook 恒为 `400` | secret 不一致；`send-webhook` 的 `-secret` 必须与服务端一致 |
| webhook 恒为 `500` | Temporal 不可达；看 `curl /readyz` 和 worker 日志 |
| UI 中 workflow 一直 `Running` | worker 未启动，或 `HERO_TASK_QUEUE` 与 worker 不一致 |
| `temporal` CLI 报 `context deadline exceeded`，但 UI 正常 | CLI 的 `localhost` 解析到 IPv6；加 `--address 127.0.0.1:7233` |
| `go run` 下载依赖超时 | 确认 `GOPROXY=https://goproxy.cn,direct` |
| 端口冲突 | 改 `HERO_HTTP_ADDR` / `--port`（gRPC）/ `--ui-port` |
| 重复投递返回 `202` 而不是 `200` | 说明创建了新的 run：检查两次 `X-GitHub-Delivery` 是否真的相同（保留了大小写与连字符） |

## 8. 本机验收记录（2026-12-04）

环境：Go 1.26.5、Temporal CLI v1.10.1（Server 1.32.2、UI 2.56.4）、Windows 11。

| 项目 | 结果 |
| --- | --- |
| Temporal 官方 Go Hello World（`hello_world_workflowID`） | UI / CLI 均为 `COMPLETED`，结果 `Hello Temporal!` |
| `issues.opened` 首次投递（worker 未启动） | `202 {"status":"started"}`，workflow `Running` |
| 运行中重放同一 delivery | `200 {"status":"duplicate"}`，`workflow count` = 1 |
| worker 启动后 | 两个 workflow 均 `COMPLETED`，activity 结果可在 UI 查看 |
| 完成后重放同一 delivery | `200 {"status":"duplicate"}`，`workflow count` = 1，`workflow result` 返回固定结果 |
| 错误签名 / 缺少签名 | `400`，无 workflow 创建 |
| 停掉 Temporal 后投递新 delivery | `500`，`/readyz` = 503 |
| 重启 Temporal 后用同一 delivery 重试 | `202`，随后 `COMPLETED`，`workflow count` = 1 |
| `HERO_TEST_TEMPORAL_ADDRESS=127.0.0.1:7233 go test ./internal/temporal -run TestIssueStarterDedup` | PASS |
| `go test ./...` | 全部通过 |

尚未验证（需要账号凭据）：真实 GitHub App + 真实仓库 issue（见第 6 节）。

## 9. P0.5：Postgres 账本 + S3 产物 + Go adapter 骨架

P0.5 把“事件只处理一次”从 Temporal 保留期提升为 Postgres 永久账本，并给 agent 留出统一的数据面接口。
以下 compose 方式已在 2026-12-07 本机（Docker Desktop 28.1.1 / Linux 容器）实际启动并验收；
Windows 保留端口 `8233`、`8333` 不可用，本机用 `18233`、`18333` 覆盖，compose 端口已参数化。

### 9.1 方式 A：Docker Compose（推荐）

```bash
cp .env.compose.example .env
docker compose up --build -d
docker compose ps
```

期望：

- `postgres`、`seaweedfs`、`temporal`、`temporal-ui`、`agentd`、`worker`、`herosd` 为 `running`；
- `migrate`、`s3init`、`temporal-init`、`temporal-namespace` 为 `exited (0)`（一次性任务）；
- `curl -i http://127.0.0.1:8080/healthz` → 200；
- `curl -i http://127.0.0.1:8090/healthz` → 200；
- Temporal UI：<http://127.0.0.1:18233>（`.env` 里 `TEMPORAL_UI_PORT=18233`；默认是 8233）。

查看一次性任务日志：

```bash
docker compose logs migrate s3init
```

> compose 会把 `5432`、`7233`、`8080`、`8090`、`18233`、`18333` 等端口绑到 `127.0.0.1`，不会暴露到局域网。
> 如果端口被 Windows 保留或本机其他进程占用，可以在 `.env` 里覆盖：
> `POSTGRES_PORT`、`TEMPORAL_PORT`、`TEMPORAL_UI_PORT`、`HERO_HTTP_PORT`、`HERO_AGENTD_PORT`、
> `SEAWEEDFS_S3_PORT` 等（见 `.env.compose.example`）。本机验证时 `8233` 和 `8333`
> 都落在 Windows 保留端口区间，分别改用 `18233` 和 `18333`。
> `deploy/seaweedfs/s3.dev.json` 和默认口令只用于本地开发，共享环境必须替换。

### 9.2 方式 B：本机二进制 + compose 基础设施

只启动基础设施：

```bash
docker compose up -d postgres seaweedfs temporal temporal-ui
cp .env.example .env
set -a && source .env && set +a
```

执行迁移、初始化 bucket、启动三个进程（三个终端）：

```bash
go run ./cmd/migrate up
go run ./cmd/s3init

# 终端 A
go run ./cmd/agentd

# 终端 B
go run ./cmd/worker

# 终端 C
go run ./cmd/herosd
```

本机模式下 `.env.example` 里的地址已经是 `127.0.0.1`：
`TEMPORAL_ADDRESS=127.0.0.1:7233`、`HERO_DATABASE_URL` 指向本机 Postgres、`HERO_S3_ENDPOINT=127.0.0.1:8333`。

### 9.3 验收：issue → adapter echo → 账本 completed

```bash
export GITHUB_APP_WEBHOOK_SECRET=local-dev-secret
export DELIVERY=22222222-2222-2222-2222-222222222222

go run ./scripts/send-webhook -delivery "$DELIVERY" -repo acme/demo -number 2 -title "P0.5 smoke"
```

期望：

- HTTP `202 {"status":"started",...}`；
- Temporal workflow `gh-issues-opened-$DELIVERY` 完成，结果为：

```json
{
  "status": "succeeded",
  "summary": "echo: P0.5 smoke",
  "agent": {"name": "echo", "version": "dev"}
}
```

- Postgres 账本：

```bash
docker compose exec postgres psql -U heros -d heros \
  -c "select delivery_id,status,attempts,workflow_id from github_deliveries order by received_at desc limit 5;"
```

期望该 delivery 最终为 `completed`。

### 9.4 验收：账本去重

workflow 完成后重放同一 delivery：

```bash
go run ./scripts/send-webhook -delivery "$DELIVERY" -repo acme/demo -number 2 -title "P0.5 smoke"
```

期望 HTTP `200 {"status":"duplicate",...}`，且 `docker compose exec postgres ...` 中该行仍只有一条。
即使 Temporal 的 24h 保留期已过，账本仍会拒绝重复。

### 9.5 验收：S3 artifact

```bash
# 本机 8333 在 Windows 保留端口区间，所以宿主机端口是 18333；
# 如果 8333 可用，改回 8333 即可。
HERO_TEST_S3_ENDPOINT=127.0.0.1:18333 \
HERO_TEST_S3_ACCESS_KEY=heros \
HERO_TEST_S3_SECRET_KEY=heros-dev-secret \
HERO_TEST_S3_BUCKET=heros-test \
go test ./internal/artifact -run TestS3Integration -v
```

期望测试创建 bucket、写入 `patch.diff`、读回并匹配内容，同时生成 PUT/GET 预签名 URL。

### 9.6 本机验收记录（2026-12-07）

| 项目 | 结果 |
| --- | --- |
| `docker compose up --build -d` | 通过；Postgres/SeaweedFS/Temporal/agentd/herosd/worker 健康，`migrate`/`s3init`/`temporal-init`/`temporal-namespace` 均 exit 0 |
| `TestPostgresLedgerIntegration` | PASS |
| `TestS3Integration` | PASS（bucket、PUT/GET、预签名） |
| compose E2E delivery `44444444-...` | `202 started`；workflow `COMPLETED`；账本 `completed`、`attempts=1` |
| 同一 delivery 重放 | `200 duplicate`；`workflow count=1`；账本 `attempts` 仍为 1 |
| `go test ./... -count=1` | 全部通过 |
| `go vet ./...` | 通过 |
| `go test -race` | 本机 Windows 工具链报 `0xc0000139`（race runtime/DLL），未作为阻断 |

未验证：P0.5 的 adapter 是 Go echo，不含 OpenHands；真实编码在 P1。
