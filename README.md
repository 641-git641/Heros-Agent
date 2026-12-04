# Hero-Agent

自托管的多智能体研发工作台：从 GitHub issue 到 PR、评审、CI/CD、镜像审核和线上运维的全链路自动化。

## 架构

- **控制面（Go）**：GitHub App 接入、Temporal 编排、配置/审批/审计、策略门禁
- **数据面（Python）**：编码（OpenHands）、评审（Open Code Review）、运维调查（HolmesGPT）
- **基础设施**：PostgreSQL、Temporal、MinIO、LiteLLM、Langfuse

## 设计约束

1. Agent 只产出 artifact（patch、报告、trajectory），合并、部署、回滚由确定性系统执行。
2. 大对象进 MinIO，Temporal payload 只传 ID 和 URI。
3. Go 控制面不碰 agent loop 和 docker socket，Python 数据面不碰业务编排和 GitHub 写操作。
4. 不可信输入（issue 正文、PR 评论、日志）不进入高权限上下文。

## 状态

初始化阶段。P0 目标：打通「GitHub 事件 → 任务 → 沙箱 → 产物 → 人审」主干。
