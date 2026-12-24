# 任务平台运行

本页用于 Coordinator/Worker 子系统，Lore 不需要这些服务。要求 Go 1.24+、MySQL 8.0.16+；本地 Compose 使用 Docker Linux Engine。状态和副作用边界见 [设计](design.md)。

## Compose

```powershell
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
docker compose up --build -d
docker compose ps
docker compose logs migration coordinator worker
```

服务包括 MySQL、Redis、独立 migration/certs、Coordinator、Worker、Jaeger、Prometheus 和 Grafana。migration 完成后才启动应用，证书为本地开发 mTLS；应用仅 Ping，不自动升级 schema。

| 入口 | 本地默认 |
| --- | --- |
| gRPC / MySQL / Redis | 127.0.0.1:18443 / 13306 / 16379 |
| Coordinator / Worker metrics | 19090 / 19091 |
| Jaeger / Prometheus / Grafana | 16686 / 19092 / 13000 |

Grafana 本地初始账号 admin / task-platform-dev-only。监控只读，不参与任务状态。`docker compose down` 保留数据；加 `-v` 会删除本地卷，只有确认不需要数据时才用。

## 配置参考

以下是直接运行平台进程的 TASK_PLATFORM 环境变量；Compose 可由其配置映射覆盖。MySQL DSN 必须 `parseTime=true&loc=UTC`，业务示例 DSN 与任务存储分开。

| Environment variable | Default | Meaning |
| --- | --- | --- |
| `TASK_PLATFORM_LOG_LEVEL` | `info` | JSON log level: `debug`, `info`, `warn`, or `error` |
| `TASK_PLATFORM_SHUTDOWN_TIMEOUT` | `10s` | Positive upper bound for graceful process shutdown |
| `TASK_PLATFORM_MAX_PAYLOAD_BYTES` | `1048576` | Positive maximum input payload size in bytes |
| `TASK_PLATFORM_MAX_RESULT_BYTES` | `1048576` | Positive maximum result size in bytes; enforced by MySQL result submission |
| `TASK_PLATFORM_MAX_ERROR_BYTES` | `1048576` | Positive maximum error size in bytes; enforced by MySQL failure submission |
| `TASK_PLATFORM_MYSQL_DSN` | none | Required Coordinator MySQL DSN, with `parseTime=true&loc=UTC` |
| `TASK_PLATFORM_FULFILLMENT_MYSQL_DSN` | none | Optional Worker DSN for the `order.fulfill.v1` learning Handler; uses a separate business table and must set `parseTime=true&loc=UTC` |
| `TASK_PLATFORM_GRPC_LISTEN_ADDR` | `:8443` | Coordinator gRPC listen address |
| `TASK_PLATFORM_MAX_RECEIVE_BYTES` | `1048576` | Positive maximum inbound gRPC message size |
| `TASK_PLATFORM_MAX_CONCURRENT_RPCS` | `64` | Positive bound for active unary RPC handlers; excess requests receive `ResourceExhausted` |
| `TASK_PLATFORM_LEASE_DURATION` | `30s` | Positive lease length returned by `AcquireTask` and used by renewals |
| `TASK_PLATFORM_RETRY_BASE_BACKOFF` / `TASK_PLATFORM_RETRY_MAX_BACKOFF` | `1s` / `1m` | Positive retry bounds; maximum cannot be below base |
| `TASK_PLATFORM_TLS_SERVER_CERT_FILE`, `TASK_PLATFORM_TLS_SERVER_KEY_FILE`, `TASK_PLATFORM_TLS_CLIENT_CA_FILE` | none | Required mTLS certificate, key, and trusted client CA files |
| `TASK_PLATFORM_LEASE_EXPIRY_SCAN_INTERVAL` / `TASK_PLATFORM_LEASE_EXPIRY_SCAN_LIMIT` | `1s` / `64` | Positive Coordinator MySQL lease-recovery cadence and per-scan bound |
| `TASK_PLATFORM_REDIS_ADDR` | `redis:6379` | Redis host and port for the non-authoritative due-task index; availability is not required for Coordinator startup |
| `TASK_PLATFORM_RECOVERY_SCAN_INTERVAL` / `TASK_PLATFORM_RECOVERY_SCAN_LIMIT` | `1m` / `128` | Positive cadence and page bound for rebuilding the Redis projection from MySQL |
| `TASK_PLATFORM_REDIS_OPERATION_TIMEOUT` | `1s` | Positive deadline applied to each best-effort Redis projection operation |
| `TASK_PLATFORM_METRICS_LISTEN_ADDR` | `127.0.0.1:9090` | Valid host and port for the monitoring-only `/metrics` endpoint; an unavailable listener disables metrics but does not change task handling |
| `TASK_PLATFORM_METRICS_COLLECTION_INTERVAL` | `10s` | Positive Coordinator cadence for MySQL state-count gauges |
| `TASK_PLATFORM_OTLP_ENDPOINT` | none | Optional OTLP/gRPC trace collector endpoint; empty keeps tracing export disabled |
| `TASK_PLATFORM_COORDINATOR_ADDR` | none | Required Worker Coordinator gRPC address |
| `TASK_PLATFORM_TLS_WORKER_CERT_FILE`, `TASK_PLATFORM_TLS_WORKER_KEY_FILE`, `TASK_PLATFORM_TLS_COORDINATOR_CA_FILE` | none | Required Worker mTLS certificate, key, and trusted Coordinator CA |
| `TASK_PLATFORM_WORKER_CONCURRENCY` | `1` | Positive fixed Worker slot count |
| `TASK_PLATFORM_WORKER_POLL_INTERVAL`, `TASK_PLATFORM_RENEW_INTERVAL`, `TASK_PLATFORM_RPC_TIMEOUT` | `1s`, `10s`, `3s` | Positive Worker timings; renewal is at most one-third of the lease and RPC timeout is shorter than renewal |

续租间隔最多为租约的三分之一，RPC timeout 小于续租间隔；容量和期限为正，最大退避不小于基础退避。配置错误在接收请求前失败。Worker 固定注册 echo、debug.sleep.v1，配置业务 DSN 后再注册 order.fulfill.v1。

## taskctl 与 loadgen

```powershell
go build -o bin/taskctl.exe ./cmd/taskctl
$certificateDirectory = Join-Path $env:TEMP ('task-platform-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $certificateDirectory | Out-Null
docker cp task-platform-coordinator-1:/certs/. $certificateDirectory
$connection = @('--addr','127.0.0.1:18443','--ca-file',"$certificateDirectory\ca.crt",'--cert-file',"$certificateDirectory\worker.crt",'--key-file',"$certificateDirectory\worker.key",'--output','json')
$submitted = & ./bin/taskctl.exe @connection submit --type echo --idempotency-key example-echo-001 --payload 'hello' --max-attempts 1 | ConvertFrom-Json
& ./bin/taskctl.exe @connection watch --timeout 30s --interval 250ms $submitted.task_id
& ./bin/taskctl.exe @connection get $submitted.task_id
& ./bin/taskctl.exe @connection cancel $submitted.task_id
```

taskctl 只有 Submit/Get/Cancel/Watch，不暴露 Worker 租约 RPC；默认单 RPC 5 秒、watch 5 分钟，只有 Succeeded 成功退出。超时后先查事实，Submit 必须原键、类型、原始 payload 和 max_attempts 重试；不用新键替代未知结果。重建证书后重新复制目录。

```powershell
go build -o bin/loadgen.exe ./cmd/loadgen
& ./bin/loadgen.exe --addr 127.0.0.1:18443 --ca-file "$certificateDirectory\ca.crt" --cert-file "$certificateDirectory\worker.crt" --key-file "$certificateDirectory\worker.key" --tasks 100 --concurrency 10 --payload 'loadgen' --max-attempts 1
```

loadgen 以有界并发提交 echo 并查询，输出吞吐和固定结果计数；提交超时记为 submission_unknown，不用新幂等键重试，不输出原始业务内容。

## 检查与外部验收

```text
powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 check
node --test internal/studio/frontend-tests/*.test.mjs scripts/tests/*.test.mjs
```

check 包含格式、普通/race、vet 和 build。CI 另有 protobuf 生成检查、MySQL repository/业务集成、Docker build 和 Compose echo；本地未配置外部环境的测试会跳过。

MySQL 集成只使用专用可清空测试库，用例会建表/清表，不得指向正常业务库：

```powershell
$env:TASK_PLATFORM_TEST_MYSQL_DSN = 'user:password@tcp(127.0.0.1:13306)/task_platform_test?parseTime=true&loc=UTC'
go test -count=1 ./internal/storage/mysql ./internal/example/fulfillment
```

真实 Compose 验收需要已启动服务与复制的证书：

```powershell
$env:TASK_PLATFORM_E2E_COORDINATOR_ADDR = '127.0.0.1:18443'
$env:TASK_PLATFORM_E2E_CERT_DIR = $certificateDirectory
$env:TASK_PLATFORM_E2E_REDIS_ADDR = '127.0.0.1:16379'
$env:TASK_PLATFORM_E2E_MYSQL_DSN = 'root:你的本地密码@tcp(127.0.0.1:13306)/task_platform?parseTime=true&loc=UTC'
go test -count=1 ./internal/e2e -run 'TestCompose(EchoTaskEventuallySucceeds|RedisLossIsRebuiltFromMySQL|ExpiredLeaseRejectsLateResultAndAllowsNewAttempt|OrderFulfillmentIsPersistedWithFencingToken)'
```

该验收会清空本地学习 Redis，保留 MySQL 任务，验证投影恢复和旧租约拒绝；不要对共享 Redis 运行。四个 migration 分别建立 tasks、履约表、trace 元数据和 task_attempts 审计，down 仅供本地验证。

## kind 故障学习

要求 Docker Linux Engine、kubectl、kind。固定集群/Namespace 为 task-platform-study，一个 Coordinator、三个 Worker、持久 MySQL 和可丢弃 Redis；不是生产高可用方案。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/k8s.ps1 validate
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/k8s.ps1 up
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/k8s.ps1 status
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/k8s-faults.ps1 acceptance
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/k8s.ps1 down
```

acceptance 覆盖 Worker 丢失、Coordinator 长停机、Redis 重建、远端旧 token 拒绝和 Worker 优雅退出。attempt/token 从 1/1 到 2/2 证明重派与 fencing，不证明 exactly-once。实际历史验证见 [实施地图](implementation.md)，新增 Handler 见 [指南](handler-guide.md)。
