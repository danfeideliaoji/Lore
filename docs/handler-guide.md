# 编写业务 Handler

Worker 只执行静态注册的受信任 Go Handler。角色卡解析、世界书、作品和互动故事当前由本地 Service 直接处理；只有实际需要可靠异步执行时再设计任务类型。

## 接口与注册

```go
type Handler func(context.Context, domain.Task) ([]byte, error)
```

在 `cmd/worker/main.go` 的 `registerHandlersWith` 静态表中注册类型。当前有开发 echo、故障用 debug.sleep.v1，以及配置业务 MySQL DSN 后的 order.fulfill.v1；没有动态加载代码或图片处理 Handler。

## 必须遵守

- 向数据库/HTTP/外部程序传播 ctx；不另开脱离 context 的副作用 goroutine。关闭或失去租约时必须返回，忽略取消会阻塞槽位和关机。
- 严格解码 payload，限制字段，拒绝未知/第二个 JSON，不修改任务原始字节。
- 普通错误按退避重试；确定不可恢复才返回 `worker.Permanent(err)`。它只使 Fail 的 retryable=false，不绕过 lease/token。
- 不直接写 tasks、task_attempts 或 Redis 来完成任务，不记录任务/业务 ID、原始输入输出、错误文本或 owner 到日志/指标/trace。

## 副作用：业务幂等与防迟到写

`internal/example/fulfillment/` 用 order_id 作为业务键，在独立事务中保存 fulfillment_ref 和任务 token：同 token 且相同意图幂等成功，更大 token 推进，较小 token 或冲突履约拒绝。token 只在同一任务内单调，不能当跨任务全局版本；业务若跨任务共享资源，应另设计资源版本协议。

```text
attempt 1 / token 1：副作用已提交，但结果上报丢失
attempt 2 / token 2：任务重派，再次进入 Handler
→ 下游按业务键确认同一意图，并拒绝后来的旧 token 1
```

平台保持 at-least-once。任务结果提交和业务事务分开，不能靠“只发一次请求”实现 exactly-once；外部 API 优先支持业务幂等键和版本条件。参考 `internal/example/fulfillment/handler.go` 与其存储实现。

## 输出和测试

结果返回必要的 `[]byte` 摘要，受 `TASK_PLATFORM_MAX_RESULT_BYTES` 限制；错误受 `TASK_PLATFORM_MAX_ERROR_BYTES` 限制。不要返回未过滤的外部响应。

测试有效/无效输入、取消、可重试/永久错误、同业务键重复、较小 token 迟到写。副作用存储测试与任务状态机测试分开：前者验证业务协议，后者验证租约和任务状态。改并发/租约须跑完整普通与 race 测试；命令见 [平台运行](task-platform.md)。
