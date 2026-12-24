# Lore

Lore 是一款在本机浏览器中使用的 AI 小说创作与角色扮演工具。导入一张角色卡，写下行动，模型会根据人物、世界书和已发生的剧情续写。想试试另一种选择时，可以从任一已保存的回合分支，随时切回原来的路线。

![Lore 工作台，中央是故事正文与物品变化，右侧是本轮使用的世界书和剧情记忆](docs/lore.png)

*截图使用仓库里的[示例角色卡](examples/old-house.json)和本地模拟模型。*

## 第一次运行

安装 **Go 1.24 或更高版本**，在源码根目录运行以下命令。首次运行需要下载 Go 依赖。网页已嵌入程序，无需安装 Node.js、Docker、MySQL 或 Redis。

```sh
go run ./cmd/lore
```

打开 [127.0.0.1:8080](http://127.0.0.1:8080/)。Windows 会自动打开浏览器。使用期间保留终端，按 Ctrl+C 退出。

1. 点击左侧「选择角色卡」，导入 `examples/old-house.json`。不填密钥也能阅读开场、切换开场和编辑世界书。
2. 要续写，在「模型设置」中填入支持原生工具调用的 OpenAI 兼容接口地址、模型名和密钥。地址填到基础路径，如 `https://api.openai.com/v1`，程序会追加 `/chat/completions`。
3. 试着输入「把铜钥匙交给柳寒衣，问她是谁在屋里弹琴。」发送后，在「本轮详情」里查看模型读了哪些设定、提交了哪些状态变化。
4. 想试试自己开门？点击「剧情树」，从开场新建分支。原路线会保留。**换卡或重新开始会重置整棵树**，详见[分支操作](docs/studio.md#剧情树与多分支)。

Windows 用户也可以在源码根目录编译一次，以后双击 `bin\Lore.exe` 启动。

```powershell
go build -trimpath -o bin/Lore.exe ./cmd/lore
```

## 写作与存档

- **控制视角**　世界模式推进场景，角色扮演模式聚焦指定人物。可为作品编写大纲和文风说明（Skill），并在每轮查看正文、人物状态和后续计划。
- **管理设定**　支持 JSON 或 PNG 角色卡和卡内世界书。可编辑条目、设为常驻，或让模型按需查阅。暂不支持从网页独立上传世界书。
- **保存与迁移**　每部作品使用独立的 SQLite 存档。导出聊天上下文只带当前线。备份所有分支时，先关闭程序，再复制完整的作品目录。旧版 JSONL 不会自动迁移。
- **了解限制**　模型可能遗漏状态变化或写出与设定冲突的内容。长篇叙事质量仍在验证中。

## 数据与隐私

应用只监听本机回环地址。**使用远程模型时，生成和摘要会把相关剧情、设定与行动发给你配置的服务商**，并可能产生费用。默认每轮最多调用模型 5 次，摘要按需另计。

作品默认在 `data/projects/`。模型设置由各作品共用，保存在其中的 `.model-config.json`。Windows 使用当前用户账户保护密钥，其他系统依赖文件权限。请勿分享配置、存档或含私人内容的上下文导出文件。换机前阅读[迁移说明](docs/studio.md#移动程序和作品)。

## 文档与开发

| 想做什么 | 从这里开始 |
| --- | --- |
| 换端口、配置模型、排查启动问题 | [使用指南](docs/studio.md) · [常见问题](docs/studio.md#常见问题) |
| 了解世界书、状态与摘要 | [世界书](docs/worldbook-markdown.md) · [故事记忆](docs/story-memory.md) |
| 接入其他客户端 | [HTTP 接口与流式响应](docs/studio-api.md) |
| 修改代码或运行测试 | [贡献指南](CONTRIBUTING.md) · [代码地图](docs/implementation.md) · [设计约束](docs/design.md) |
| 报告安全问题 | [安全说明](SECURITY.md) |

仓库还包含独立的 Go 分布式任务平台，模块名沿用 `task-platform`。它提供幂等提交、租约重派和至少一次执行，业务处理器需自行保证副作用幂等。Lore 直接调用模型，运行时无需启动这个平台。详见[平台部署](docs/task-platform.md)、[处理器开发](docs/handler-guide.md)和[源码阅读路线](docs/learning-guide.md)。

## 许可与致谢

Lore 使用 [Apache License 2.0](LICENSE)。部分交互设计和代码参考或改编自 [Denova](https://github.com/alfredxw/denova)，具体来源与改动见[第三方说明](third_party/denova/NOTICE.md)及[上游许可证](third_party/denova/LICENSE)。
