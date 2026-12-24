# 世界书文件与编辑

JSON/PNG 角色卡或独立世界书先由 `internal/sillytavern` 纯解析；`internal/worldbook` 保存原始 JSON 和每条 Markdown。脚本与未知扩展保留原文，不执行高级加载规则。

## 公共库与作品副本

公共世界书库通常位于 `data/worldbooks`，网页编辑 `data/projects/<作品ID>/worldbooks`。已有公共书通过作品面板“复制并绑定”，包括当前人工修改；之后只编辑副本，不自动同步。内嵌书随角色卡直接进入作品。已有绑定优先于环境预加载；改绑定保留故事，编辑另一书不切故事。预加载配置见 [Lore](studio.md)。

当前通过带内嵌世界书的角色卡导入新设定。独立 JSON 的纯解析和文件库接口保留，网页暂没有独立书上传；旧世界书命令行已移除。

## 文件格式

```text
wb_<原始 RawBook 的 SHA-256>/
  book.json
  source.json
  entries/青云宗_000001.md
```

书身份取原始字节摘要；相同 RawBook 复用完好库并保留人工编辑，损坏则拒绝覆盖。JSON 字节不同可形成另一书。`source.json` 是不可编辑原档；运行时使用人工编辑后的 Content/Keys/Enabled，RawBook/原条目的 RawEntry 仍表示来源原文。网页新增条目没有导入原文，不伪造 RawEntry。

条目示例：

```markdown
---
version: 1
id: wb_<64位摘要>_000001
source_index: 0
uid: 7
name: 青云宗
keys: [青云宗, 宗门]
secondary_keys: [山门]
enabled: true
constant: true
---
青云宗位于青云山脉，以剑修为主。
```

可改 name、keys、secondary_keys、enabled、constant 和正文，保留身份与末尾编号。`enabled: false` 禁用，`null` 默认启用。启用的 `constant: true` 条目每轮完整注入，`constant: false` 使用普通关键词召回，兼容原档 `constant`。常驻条目的正文、显示名称和格式计入整轮上下文容量。关键词大小写不敏感，次关键词也算命中。

名称不决定身份，文件名为清理后的名称加六位原顺序号，空名用“未命名”，名称部分最多 120 UTF-8 字节；旧编号文件可读。改 name 不必改文件名，网页编辑保留已有文件路径。

## 网页编辑

“世界书”按名称/关键词/正文搜索，每页 30 条，选择条目编辑完整字段。点击列表上方「新增条目」，填写名称和正文，按需设置触发词或勾选「常驻（每轮注入）」，然后「保存新增条目」；名称和正文必填。新增后也可选中继续修改，或禁用条目。保存后下一轮重新读取；旧回合保留当时召回结果。未保存切换/关闭有页内确认，版本冲突保留草稿，响应丢失先只读回查。

读写需当前 story_id；保存还需单条 revision。GET `/api/worldbooks` 读目录，GET `/api/worldbook` 分页，GET/PUT `/api/worldbook/entries/{index}` 读/完整保存条目，index 从 0 开始；PUT 需要提供完整的原有条目字段，省略 `constant` 时保留当前设置。POST 可省略 `constant` 创建普通条目。scope=current/library 选择绑定书/作品库，不接受任意路径，公共库另走作品接口。

POST `/api/worldbook/entries` 使用 story_id/scope/book_id/request_id 及完整条目字段新增。相同请求 ID 和相同初始字段返回已建条目，即使条目后来被修改也不覆盖；同 ID 不同初始字段冲突。GET `/api/worldbook/entry-requests/{request_id}` 只读核对新增结果。创建前将请求身份与字段存入浏览器，结果未知时字段冻结并保留，刷新后打开世界书可「确认上次新增」；确认前不会换 ID 另写。关闭待确认表单会保留原请求。

生成期间可查看和准备草稿，保存等行动结束。网页暂不支持独立书上传或删除条目。名称修改不改已有文件路径，原顺序、ID/UID 和原档保留。

旧书的 book.json v1 与来源 Markdown 不变。首次新增将清单升级到 v2，added_entries 同时保存初始请求字段、请求 ID 和当前字段；新增条目排在原条目之后，单文件原子替换是新增与修改新增条目的提交边界。清单的 entry_count 仍记录原档条数，目录/API 展示原条目与新增条目之和。复制到作品时保留新增记录。原有条目仍按原 Markdown 修改；新增不经过多文件分别发布。

## 写入与容量

条目采用字节版本、书级系统锁、临时文件 Sync 与单文件原子替换，旧文件在 `.entry-backups`。外部编辑器不遵守锁，不能保证任意外部进程的原子 CAS。导入在临时目录写齐后发布；无效 UTF-8、损坏/缺失/额外条目、非法身份和符号链接明确拒绝。

| 对象 | 上限 |
| --- | --- |
| PNG 文件 / 独立 JSON 角色卡 | 16 MiB / 4 MiB，PNG 解码元数据无独立上限 |
| 库目录 / 每书条目 | 2000 / 10000 |
| YAML 头 / 单条正文 / 整书编辑文件 | 64 KiB / 4 MiB / 16 MiB（v2 含清单与新增请求记录） |
| 条目备份 | 每书 2048 份、64 MiB，满则拒绝保存，不自动删除 |

参数/版本冲突分别 400/409，容量 507；替换结果未知 503 + save_unknown，先只读回查。文件系统与故事恢复边界见 [设计](design.md)。测试使用临时库，正常用户书不作修改验收目标。
