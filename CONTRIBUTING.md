# 参与 Lore 开发

从 [README](README.md) 运行示例。改动前可按[代码地图](docs/implementation.md)定位入口，并查阅[项目设计](docs/design.md)。若变更存档格式、HTTP 契约或任务语义，请同步更新设计和兼容性测试。

## 复现与提交

- 报告问题时请写明操作系统、Go 版本、复现步骤、预期行为和实际结果。模型相关问题可注明接口类型及是否支持工具调用。
- 优先用 `examples/old-house.json` 或自行编写的最小示例。请勿上传真实作品或包含密钥的请求。安全问题按[安全说明](SECURITY.md)私下报告。
- 每个拉取请求聚焦一个问题。修复缺陷时先补充可以复现的测试，说明改动影响、验证结果和跳过项。

## 本地检查

在仓库根目录运行。需要 Go 1.24+ 和 Node.js 22+。竞态检测还需要启用 CGO 并安装适用的 C 编译器。前端使用 Node 内置测试框架，无需安装 npm 包。

```sh
gofmt -l cmd internal api
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./...
node --test internal/studio/frontend-tests/*.test.mjs
```

`gofmt -l` 输出应为空。若修改了界面与服务的交互，再运行以下联调测试。测试使用独立目录、合成角色卡和模拟模型，覆盖行动去重、保存、剧情分支及重启恢复。

**PowerShell**

```powershell
go build -o bin/Lore.exe ./cmd/lore
$env:LORE_BROWSER_BINARY = (Resolve-Path bin/Lore.exe).Path
node --test scripts/tests/*.test.mjs
node scripts/studio-streaming-acceptance.mjs
```

**Linux 或 macOS**

```sh
go build -o bin/lore ./cmd/lore
export LORE_BROWSER_BINARY="$PWD/bin/lore"
node --test scripts/tests/*.test.mjs
node scripts/studio-streaming-acceptance.mjs
```

未设置程序路径时，Node 测试中的联调用例会跳过，独立流式脚本则会查找 `bin/Lore.exe`。MySQL、Compose、外部 Worker 和真实角色卡测试另有前置条件，请查看 [任务平台运行](docs/task-platform.md) 和 [世界书](docs/worldbook-markdown.md)。只在专用测试环境中运行数据库与故障实验。
