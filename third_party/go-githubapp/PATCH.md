# PATCH：go-githubapp v0.47.2

## 当前改动

**无。**

`third_party/go-githubapp/githubapp/` 下的每个文件都与上游
`29c95a112eafd2080c069121711cf36f00e993c0`（`v0.47.2`）逐字节一致，
仅做了文件集合裁剪（见 `ORIGIN.md`）。所有业务行为都在
`internal/githubwebhook` 适配层完成。

## 为什么 P0 不需要打补丁

需求与上游默认行为正好吻合：

- **签名校验**：`dispatcher.go` 使用 `github.ValidatePayload` 校验
  `X-Hub-Signature-256`，失败返回 400，不会调用 handler。
- **「Temporal 确认后才回 200」**：`DefaultScheduler` 在调用方 goroutine 内同步执行
  handler 并返回错误；`NewEventDispatcher` 的默认 scheduler 就是 `DefaultScheduler`。
  因此 handler 返回 nil 时，`StartWorkflow` 已经被 Temporal 接受。
  未使用 `AsyncScheduler` / `QueueAsyncScheduler`——它们会先回 200 再执行 handler，
  正是本项目要避免的「事件显示已接收、任务却没创建」。
- **自定义响应**：handler 通过 `SetResponder` 返回 JSON（202 started / 200 duplicate）。
- **失败返回 5xx**：handler 返回非 `ValidationError` 错误时，默认错误回调回 500，
  GitHub 会重试；重试由 Temporal workflow ID 去重兜底。

## 后续需要改上游行为时

必须在本文件记录，格式如下：

| 上游文件 | 函数/行 | 改动 | 原因 | 覆盖测试 |
| --- | --- | --- | --- | --- |
| `githubapp/xxx.go` | `Foo()` | …… | …… | `internal/...` |

原则：

1. 优先在 `internal/githubwebhook` 用 adapter 解决，不改 `third_party/`。
2. 必须改时，保持改动最小、保留版权头，并同步升级 `ORIGIN.md` 的版本与 commit。
3. 业务逻辑（去重判定、workflow 启动、响应码策略）一律留在 `internal/`。
