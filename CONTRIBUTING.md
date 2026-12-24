# 参与 Lore 开发

从 [README](README.md) 运行示例。改动前可按[代码地图](docs/implementation.md)定位入口，并查阅[项目设计](docs/design.md)。若变更存档格式、HTTP 契约或回合提交规则，请同步更新设计和兼容性测试。

## 复现与提交

- 报告问题时请写明操作系统、Go 版本、复现步骤、预期行为和实际结果。模型相关问题可注明接口类型及是否支持工具调用。
- 优先用 `examples/old-house.json` 或自行编写的最小示例。请勿上传真实作品或包含密钥的请求。安全问题按[安全说明](SECURITY.md)私下报告。
- 每个拉取请求聚焦一个问题。修复缺陷时先补充可以复现的测试，说明改动影响、验证结果和跳过项。

## 本地检查

在仓库根目录运行。需要 Go 1.24+ 和 Node.js 22+。竞态检测还需要启用 CGO 并安装适用的 C 编译器。前端使用 Node 内置测试框架，无需安装 npm 包。

```sh
gofmt -l cmd internal
go mod tidy -diff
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

未设置程序路径时，Node 测试中的联调用例会跳过，独立流式脚本则会查找 `bin/Lore.exe`。

## 角色卡与世界书

`TestLocalCardAcceptance` 默认导入 [示例卡](examples/old-house.json)，在临时目录检查条目编辑、重导入、检索和禁用。要检查自己的角色卡，可将 `LORE_WORLDBOOK_CARD` 设为含非空世界书的卡片绝对路径，再运行以下命令。测试结束后请取消该环境变量，避免后续测试读取个人文件。

```sh
go test -count=1 -run '^TestLocalCardAcceptance$' ./internal/worldbook
```
