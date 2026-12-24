# 实施地图

语义以 [项目设计](design.md) 为准；本页只维护代码位置、阶段和实际验证。

## 当前功能

Lore 的入口是 `cmd/lore`，网页随 Go 程序嵌入。作品各自持有 SQLite 数据库，剧情分支共享分叉前的事件。导出聊天上下文只带当前故事线。旧版 JSONL 保留在原处，不会自动导入。

| 部分 | 已实现 | 待验证或未实现 |
| --- | --- | --- |
| M0–M8 任务平台 | MySQL 状态/审计、幂等、租约/fencing、重试、mTLS、有界 Worker、Redis 恢复、可观测性、Compose/kind 学习环境 | 保持单 Coordinator、at-least-once；不扩展设计中的排除项 |
| C1–C7 内容业务 | 卡片解析、世界书 Markdown/编辑、作品与手写章节、故事日志/状态/摘要/恢复；SQLite 存档 | 无自动章节生成、向量记忆或生产导入预览 |
| C8 默认 agent | 原生提交/回执、一次有效响应完成、缺失模块补交、跨轮计划、规划/预算设置 | 真实接口工具兼容性和长程叙事质量尚未验收 |
| Agent 世界书查阅 | Denova 风格目录、关键词 OR/AND、按 ID/唯一名称读取、正文分页、有界只读快照、流式状态与回合记录 | 真实模型选材与长程叙事效果未验收；搜索为字面子串，不是向量检索 |
| 作品 Skill | 网页新建/编辑/移除文风说明、按作品勾选、草稿恢复、下一轮启用全文注入 | 本地编写入口；真实模型遵循效果与移动端人工验收待完成 |
| 长篇状态字段 | 故事级人物/世界字段、六种值类型、手动初始值与修正、三种题材预设、模型提交、日志恢复、进度及排序 | Denova 完整模板和特质系统未移植；真实模型长程状态效果待验收 |
| Lore 持续推送 | POST SSE 协商、正文/公开思考/工具增量、请求绑定取消、有界队列、临时视图与存档回查 | 自动化及桌面/手机尺寸浏览器验收已有记录；物理手机与真实模型持续推送待验收 |

## 聊天上下文迁移

实施顺序为当前故事与世界书的可移植数据、暂存校验和新作品发布、HTTP 与作品库入口、往返及异常测试。入口见 `internal/studio/context_transfer.go`、`internal/studio/assets/project-client.mjs`，存档处理见 `internal/storymemory/portable.go`、`internal/worldbook/portable.go` 和 `internal/project/import.go`。

## 代码位置

| 位置 | 职责 |
| --- | --- |
| `cmd/lore/` | 环境、作品恢复/预加载、HTTP 生命周期 |
| `internal/studio/server.go`、`internal/studio/project_http.go` | 故事、配置、作品 HTTP 参数与错误映射 |
| `internal/studio/memory.go`、`internal/studio/memory_model.go` | 行动幂等、摘要、上下文和 Agent 统一提交 |
| `internal/studio/agent_turn.go`、`internal/studio/agent_submission.go` | 有界模型循环、草稿、模块校验与 ready 回执 |
| `internal/studio/agent_state.go`、`internal/studio/summary_context.go` | 状态提案按地址保留/出处校验、摘要原文来源与有界回退 |
| `internal/studio/agent_lore.go`、`internal/studio/agent_lore_tools.go` | 本轮世界书快照、简短目录、list/read 原生工具、分页与主动读取预算 |
| `internal/studio/agent_plan.go`、`internal/studio/agent_plan_sections.go` | 计划文档与 H2 小节更新 |
| `internal/studio/agent_wire.go`、`internal/studio/llm.go` | 原生工具协议与共用 HTTP 传输 |
| `internal/studio/llm_stream.go`、`stream_event.go`、`action_stream_http.go` | 上游 SSE 累积、本轮观察事件、有界 HTTP 写出与终态 |
| `internal/studio/agent_validation.go`、`internal/studio/model_rate_limit.go` | Agent 增量/正文来源检查和可取消限流等待 |
| `internal/storymemory/legacy_note.go` | 仅旧日志说明兼容，不参与生成 |
| `internal/studio/project.go`、`internal/project/` | 作品隔离、迁移、资料版本、备份归档 |
| `internal/project/skills.go`、`internal/studio/project_skills.go` | Skill 字段/容量校验、旧调用兼容、启用全文上下文 |
| `internal/studio/assets/project-skills.mjs`、`skill-editor.mjs` | Skill 草稿规则、选择与完整正文编辑 |
| `internal/studio/assets/editor-state.mjs`、`project-client.mjs` | 编辑共用准入、作品操作互斥、确认后复核、草稿恢复与保存结果核对 |
| `internal/storymemory/branches.go`、`internal/studio/branches.go`、`internal/studio/assets/branches.mjs` | 剧情树重放、版本校验与网页管理 |
| `internal/storymemory/` | SQLite 事件、状态、摘要、计划、锁与恢复 |
| `internal/sillytavern/`、`internal/worldbook/` | 纯解析和可编辑文件库 |
| `internal/studio/index.html`、`internal/studio/assets/` | Go 内嵌的实际网页 |
| `internal/studio/assets/workbench.mjs` | 页签、显示偏好、专注阅读、响应式抽屉与输入框布局 |
| `internal/studio/assets/action-stream.mjs`、`live-turn.mjs` | SSE 字节解码、身份/序号校验、独立预览与逐帧渲染 |
| `internal/domain/` | 任务状态、提交比较、attempt/token、退避 |
| `internal/storage/mysql/` | 显式事务、条件写、行映射、审计与恢复分页 |
| `internal/coordinator/`、`internal/schedule/` | 任务用例、租约过期与 Redis 投影恢复 |
| `internal/worker/`、`internal/transport/grpc/` | 固定槽位、续租/上报、mTLS RPC |
| `cmd/coordinator/`、`cmd/worker/` | 平台依赖组装和关闭 |
| `cmd/taskctl/`、`cmd/loadgen/` | 管理 RPC 客户端、有界 echo 压测 |
| `internal/example/fulfillment/`、`internal/example/debugsleep/` | 业务幂等/fencing 示例、可取消故障延迟 |
| `internal/lifecycle/`、`internal/config/`、`internal/observability/` | 后台任务退出、配置校验和固定标签观测 |
| `migrations/`、`internal/e2e/`、`deploy/kubernetes/` | schema、外部服务验收、kind 学习部署 |

网页经持久服务生成；`NewService` 的无存档调用保留给已有嵌入/测试调用方，不是网页启动入口。主故事链路是 `SendActionRequest → 按需摘要/上下文 → agentTurn → journal.CommitContext`。已确认请求先返回原结果，新行动才读取作品资料。任务链路为 `RPC → Coordinator → MySQL 事务 → best-effort Redis`；Worker 只经 RPC 领取/续租/报告。

## 验证范围

[贡献指南](../CONTRIBUTING.md)列出了全库测试、竞态检查及本地模拟模型的联调方式。CI 配置见 [ci.yml](../.github/workflows/ci.yml)。外部数据库、容器和实际模型需要各自的运行条件，跳过的项目应单独记录。真实模型的长程叙事质量尚未完成验收。

更多内容见[源码阅读路线](learning-guide.md)和[平台运行](task-platform.md)。
