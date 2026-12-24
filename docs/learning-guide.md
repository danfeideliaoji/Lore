# Go / MySQL 源码阅读路线

建议先沿请求读数据流，再看语法与并发细节。下面分本地故事和任务平台两条路线；职责图和约束以 [设计](design.md) 为准，不要求把整个仓库按目录读完。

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

## 2. MySQL 从连接和查询开始

先读 `cmd/coordinator/main.go` 的 runWithDependencies：传入 sql.Open 建立 `*sql.DB` 连接池对象，随后 Repository.Ping 用 PingContext 验证连接。sql.Open 成功不代表数据库已连通。业务连接也可看 `cmd/worker/main.go` 的 openFulfillmentStore。

接着追：

```text
mysql.Repository.Get
→ getTaskByID(ctx, r.db, taskID)
→ QueryRowContext(... WHERE task_id = ?, taskID)
→ Scan(row.scanDestinations()...)
→ row.toTask()
→ domain.Task
```

Get 在 `internal/storage/mysql/repository.go`，查询和行映射在 `internal/storage/mysql/repository_rows.go`。逐项理解：

- `ctx` 传超时/取消；`?` 参数由驱动绑定，不能拼用户输入为 SQL。
- QueryRowContext 返回 `*sql.Row`，查询或无结果错误通常在 Scan 时取得。
- Scan 需要地址以填变量；`...` 将切片展开为多个参数。
- sql.NullString/NullTime 区分 SQL NULL 和零值，再由 toTask 转成领域表示。
- sql.ErrNoRows 映射到领域的未找到错误；其他失败用 `%w` 保留错误链。
- taskRowQuerier 是小接口，使 `*sql.DB` 与 `*sql.Tx` 复用同一行读取逻辑。

先看懂三条 SQL 的意思，再读 Repository 实现：

```sql
SELECT task_id, state, attempt FROM tasks WHERE task_id = ?;
INSERT INTO tasks (...) VALUES (...);
UPDATE tasks SET state = ? WHERE task_id = ? AND state = ?;
```

第二条只示意插入结构。条件 UPDATE 的作用不是“先查再写”，而是让数据库判断当前状态仍满足要求；RowsAffected 与事务提交共同决定是否成功。

## 3. 一次任务从提交到完成

```text
taskctl / 业务客户端 → gRPC → Coordinator → MySQL
Worker 槽位 → Acquire → Handler → Complete 或 Fail
                    ↘ 周期 Renew
MySQL 提交后 → best-effort Redis 投影
```

| 阅读位置 | 核心问题 |
| --- | --- |
| `api/taskplatform/v1/task_service.proto` | 管理 RPC 与 Worker RPC 各传什么 |
| `internal/domain/task.go`、`internal/domain/retry.go` | 状态机、幂等比较、attempt/token 与退避 |
| `internal/coordinator/service.go` | 用例如何使用时钟与存储，不承担业务执行 |
| `internal/storage/mysql/repository_submit.go` | 唯一键如何解决同键并发提交 |
| `internal/storage/mysql/repository_lease.go` | 到期选择、SKIP LOCKED、领取、续租、过期 |
| `internal/storage/mysql/repository_mutations.go` | 完成、失败、取消为何都需要条件写 |
| `internal/worker/worker.go` | 固定槽位、runTask、租约和结果上报 |

提交链路是 SubmitTask → Service.Submit → Repository.Submit，MySQL 提交后再更新 Redis。Acquire 当前直接从 MySQL 选取，Redis 只有可恢复写投影；它不在领取读取路径上。

状态表看的是当前事实；task_attempts 只追加审计，两者同事务。不要从审计推算当前可运行状态，也不要把 Redis 成员存在当作成功领取。

## 4. 事务、租约和重复调用

Submit 用幂等唯一键与相同原始比较元组返回原任务。Acquire 在短事务内锁定候选，递增 attempt/token，写入租约。续租和结果写比较四元组 task_id/attempt/token/owner，还要租约有效与 Running。

考虑这条时间线，再去找每个 WHERE 条件：

```text
旧 Worker：领取 token 1 → 网络中断 → 恢复后提交旧结果
新 Worker：租约到期后领取 token 2 → 完成
数据库：只允许当前有效 token，拒绝旧结果覆盖
```

attempt 用于次数和退避，token 用于拒旧；目前常同值不代表职责相同，也不能跨任务比较。取消与完成并发，以先提交者为准。查询发现 Succeeded 后，迟到失败不能回退它。

RPC 超时只表示客户端不知道结果。Submit 原键原参数重试；Cancel/Complete/Fail 先查事实，只有仍持有效租约才继续报告。看 `internal/transport/grpc/` 与相应 *_test.go，确认重复完成与旧 token 的行为。

## 5. Go 写法沿代码学

| 写法 | 在这里找 |
| --- | --- |
| 小接口与依赖注入 | taskRowQuerier、Coordinator Store、时钟与 jitter |
| 接收者和指针 | Repository 方法、sql.DB、状态快照拷贝 |
| defer 与错误 | Rollback/Close/Unlock，以及 `%w`、errors.Is/As |
| context | QueryRowContext、模型 HTTP、Worker Handler 与续租 |
| channel / select | runTask 的完成、取消、续租拒绝和本地租约截止 |
| mutex / atomic | Service 状态快照、忙标志、Worker 活跃数 |
| struct tag / omitempty | HTTP JSON 与旧日志新字段兼容 |
| 表驱动测试 | domain 状态机、协议边界与配置校验 |

每看到 goroutine 都问：数量由谁限制、如何取消、谁等待结束。`internal/lifecycle/group.go` 管理固定后台任务；Worker 不会因任务变多而无限起 goroutine。静态 Handler 忽略 ctx 时无法被 Go 安全强杀。

## 6. 副作用与恢复

看 `internal/example/fulfillment/`：order_id 是业务键，同 token 相同意图幂等，较小 token 拒绝，业务事务独立于任务状态。业务已提交而 Complete 丢失时仍会重派，所以整体是 at-least-once。

看 `internal/coordinator/recovery.go`：启动和周期分页从 MySQL 恢复到期投影，Redis 丢失不丢任务。配置检查在 `internal/config/`，观测在 `internal/observability/`；trace/指标不能参与状态判断。

## 7. 用检查验证理解

```text
go test ./internal/domain ./internal/storymemory
go test ./internal/studio ./internal/worldbook
go test ./...
go test -race ./...
```

数据库和故障实验见 [运行指南](task-platform.md)，仅对专用测试库与学习环境执行。没有外部服务时的 skip 不能算集成通过。

能解释以下问题就继续下一层：为什么 sql.Open 后还要 Ping？同键并发为何只生一个逻辑任务？谁判断租约有效？Redis 丢失怎么恢复？正文和计划什么时候成为事实？超时后为什么不能换一个行动 ID？每次按代码位置→输入→校验→写入→错误返回复述即可，不用抄大段源码。
