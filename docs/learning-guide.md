# Lore 源码阅读路线

用[示例卡](../examples/old-house.json)发出一次行动，沿着请求看模型读到了什么、哪些数据会落盘，以及切换分支时程序如何恢复进度。约束见[项目设计](design.md)。

## 1. 先看一轮故事

```text
HTTP /api/action
→ studio.Service.SendActionRequest
→ 原 ID 查重 / 按需摘要 / 上下文
→ agentTurn → 原生工具提交与草稿校验
→ storymemory.Store.CommitContext → SQLite 事务提交
```

| 阅读顺序 | 看懂什么 |
| --- | --- |
| `cmd/lore/main.go`、`cmd/lore/project.go` | 配置、服务组装，为什么先恢复作品再考虑预加载 |
| `internal/studio/server.go` | 请求结构、单 JSON、参数限制和错误映射 |
| `internal/studio/memory.go` | 原 ID 返回、一次生成、配置快照、取消和会话版本 |
| `internal/studio/project.go`、`internal/studio/context.go`、`internal/studio/memory_model.go` | 哪些资料进入模型，历史如何摘要，手写章节为何不等于事实 |
| `internal/studio/agent_turn.go`、`internal/studio/agent_submission.go` | ready、缺失模块补交、预算、合格草稿与失败候选 |
| `internal/studio/agent_wire.go`、`internal/studio/llm.go` | Go 结构如何编码成模型 HTTP，以及超时和工具响应 |
| `internal/storymemory/journal.go`、`internal/storymemory/types.go` | 何时成为持久事实，写入未知为什么要重启读回 |

配合 `internal/studio/agent_turn_test.go` 和 `internal/studio/agent_boundaries_test.go`：先预测一次调用、原 ID 重试、取消时应写几条日志，再看断言。历史存档兼容只在 `internal/storymemory/legacy_note.go` 保留，不需要先读。

## 2. 世界书怎样影响下一轮

从 [角色卡解析](../internal/sillytavern/json.go) 进入 [世界书存储](../internal/worldbook/)。对照 [导入测试](../internal/worldbook/acceptance_test.go)，看程序如何保留原卡、写出 Markdown 条目，并在重新导入时保留用户编辑。

[主动查阅工具](../internal/studio/agent_lore_tools.go)允许模型在生成正文前查询和读取条目。查看[世界书编辑测试](../internal/studio/worldbook_editor_test.go)，可以跟踪网页修改如何进入下一次模型请求。

## 3. 保存、分叉与恢复

[剧情日志](../internal/storymemory/journal.go)负责校验回合，[SQLite 存储](../internal/storymemory/sqlite.go)负责事务写入。对照[分支测试](../internal/storymemory/branches_test.go)，观察同一个历史节点如何衍生出拥有不同状态的两条故事线。切换路线时，服务使用目标线的故事 ID 和回合号。

[本地联调测试](../scripts/tests/studio-browser.test.mjs)会启动真正的 Lore 程序和模拟模型，依次验证请求去重、重启、创建分支、拒绝旧页面写入和切回主线。运行方法见[贡献指南](../CONTRIBUTING.md)。
