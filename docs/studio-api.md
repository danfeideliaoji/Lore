# Lore HTTP 接口手册

本文面向阅读源码和调用 Lore 的开发者，介绍 Lore 的本地 HTTP 接口，不包含独立任务平台的 gRPC API。

## 1. 调用约定

- 默认地址：`http://127.0.0.1:8080`，启动命令：`go run ./cmd/lore`。端口可通过 `PORT` 修改。
- 以下以正常启动的**持久化、多作品服务**为准。仅嵌入/测试使用的无作品或无存档 Service 兼容分支不作为客户端契约。
- 服务一次只有一个当前作品。切换作品会改变整个服务的当前作品，多浏览器标签页也共享这一选择。
- JSON 请求使用 `Content-Type: application/json`，响应为 `application/json; charset=utf-8`。上传角色卡使用 `multipart/form-data`。
- JSON 写接口拒绝未知字段和多个 JSON 值。PUT 按完整对象保存，不支持局部 PATCH；客户端应先 GET，再修改完整字段后提交。
- 当前没有统一的业务错误码字段；使用 HTTP 状态码和错误对象判断。成功响应也没有统一包装，不能假定都有 `success` 字段。
- 本地服务监听回环地址，没有用户登录或公网鉴权体系。模型 API key 是后端调用模型的凭据，不是 Lore 请求的 Authorization。
- 示例中的 `<story_id>`、`<revision>`、`<book_id>` 等是占位符，必须替换为读取接口返回的值。响应示例描述结构，不代表真实模型验收结果。
- 切片字段可能是 `[]` 或 `null`，尚未开始故事时状态映射也可能为 `null`；带 `omitempty` 的字段可能缺省。客户端应按各字段语义处理。

### 身份与版本字段

| 字段 | 来源与用途 |
| --- | --- |
| `project_id` | 作品标识；新建时使用 `p_` 加 32 位小写十六进制字符，如 `p_11111111111111111111111111111111`。不要用作品标题代替 |
| `story_id` | 从 `session.memory.story_id` 或 `/api/memory` 获取。分叉、切换路线、换卡及重开都会改变它；旧故事请求返回冲突 |
| `expected_turn_id` | 客户端看到的最后回合编号；初始为 0。新行动传当前 `memory.turn_id`，换卡必须传；不是故事日志内部的 revision |
| `revision` | GET 作品/条目返回的不透明版本字符串；保存时原样回传。作品版本与条目版本分别管理 |
| `request_id` | 客户端为一次逻辑写入生成并保存的固定标识。行动与世界书新增各有自己的查重范围，不能每次网络重试都换 ID |

没有角色卡的作品仍有 `story_id`，形式为 `empty:<project_id>`；它用于当前作品身份检查和世界书访问，不代表已经可以生成故事。

### 通用错误格式

通常为：

```json
{"success": false, "error": "故事版本或行动请求发生冲突"}
```

写入结果未知存在以下三种实际格式，客户端必须检查标志，不能只看 `success`：

```json
{"success": false, "commit_unknown": true, "error": "存档写入结果未知；请关闭并重新打开存档进行恢复"}
```

```json
{"commit_unknown": true, "error": "作品写入结果待确认，请重启服务后读取"}
```

```json
{"save_unknown": true, "error": "条目保存结果待确认，请重新读取检查"}
```

这三种均为 HTTP 503。`commit_unknown` 应停止后续写入，正常关闭、重启服务后读回；`save_unknown` 应先只读回查条目。超时或断网也只表示结果未知，不能断言服务端未执行。

## 2. 接口索引

导入聊天上下文成功返回 HTTP **201**，其余接口成功返回 **200**。

| 方法与路径 | 用途 | 成功响应 |
| --- | --- | --- |
| `GET /api/session` | 当前会话、角色、历史、配置 | SessionState |
| `GET /api/memory` | 状态、摘要、计划、忙碌/恢复标志 | MemoryStatus |
| `POST /api/config` | 修改模型和回合配置 | success/message |
| `POST /api/card/upload` | 上传角色卡并开始新故事 | success/card/memory |
| `POST /api/action` | 提交一次行动 | success/turn/story_id |
| `POST /api/branches` | 分叉、切换、重命名或删除故事线 | success |
| `POST /api/restart` | 重开故事并重置整棵剧情树 | success/message/memory |
| `GET /api/project/context` | 下载当前故事和作品资料 | JSON 附件 |
| `POST /api/project/context` | 导入为独立作品 | 201，id/title |
| `GET /api/projects` | 作品目录 | current_id/items |
| `POST /api/projects` | 创建作品，不切换 | Document |
| `GET /api/project` | 当前作品完整资料 | ProjectSnapshot |
| `PUT /api/project` | 保存当前作品资料 | ProjectSnapshot |
| `DELETE /api/project` | 将作品移到回收站 | ProjectSnapshot |
| `GET /api/project/character` | 读取主角色 | CharacterDocument |
| `PUT /api/project/character` | 保存主角色 | CharacterDocument |
| `GET /api/story/state-schema` | 读取状态模板 | StateSchemaDocument |
| `PUT /api/story/state-schema` | 保存状态模板 | StateSchemaDocument |
| `GET /api/story/state-value` | 读取状态 | StateValueDocument |
| `PUT /api/story/state-value` | 修正一个字段 | StateValueDocument |
| `POST /api/project/open` | 切换当前作品 | ProjectSnapshot |
| `GET /api/project/worldbooks` | 可复制的公共世界书目录 | books |
| `POST /api/project/worldbook` | 复制并绑定公共世界书 | ProjectSnapshot |
| `GET /api/worldbooks` | 当前作品可查看的世界书目录 | story_id/books |
| `GET /api/worldbook` | 条目搜索、分页 | EntryPage |
| `GET /api/worldbook/entries/{index}` | 读取完整条目 | Entry |
| `PUT /api/worldbook/entries/{index}` | 保存完整条目 | Entry |
| `POST /api/worldbook/entries` | 新增条目 | Entry |
| `GET /api/worldbook/entry-requests/{request_id}` | 只读查询新增结果 | Entry |

页面另有 `GET /` 和 `GET /assets/` 静态资源入口，返回 HTML/资源，不属于 JSON API。

## 3. 会话与配置

### GET /api/session

无参数。示例：`GET /api/session`。返回 SessionState，例如未加载角色卡时：

```json
{
  "has_card": false,
  "card": null,
  "history": null,
  "is_configured": false,
  "llm": {
    "api_base": "https://api.openai.com/v1",
    "model": "gpt-4o-mini",
    "planning_enabled": true,
    "max_turn_calls": 5
  },
  "memory": {
    "recovery_required": false,
    "persistent": true,
    "story_id": "empty:p_11111111111111111111111111111111",
    "turn_id": 0,
    "busy": false,
    "state": {"inventory": null, "relations": null, "goals": null, "knowledge": null, "source_turns": null},
    "summary": {"covered_turn": 0, "text": ""}
  },
  "project": {"id": "p_11111111111111111111111111111111", "title": "我的作品"}
}
```

加载后 `card` 为 CardSummary，`history` 为 Turn 数组，见第 7 节。`llm` 可含 `thinking_mode`，永远不返回 `api_key`。`is_configured` 表示地址、模型、密钥非空，不保证上游接口可用。

此接口直接返回当前内存快照；恢复需求通过 `memory.recovery_required` 表达，不会因为该标志为 true 就自动返回 503。

### GET /api/memory

无参数。示例：`GET /api/memory`。响应就是上例的 `memory` 对象，没有外层 `memory` 包装。可选 `plan` 是当前完整计划字符串；为空时省略。`busy` 表示正在生成，`persistent` 表示启用了故事存档。

### POST /api/config

请求示例：

```json
{
  "api_base": "https://api.openai.com/v1",
  "model": "gpt-4o-mini",
  "api_key": "<your-key>",
  "clear_api_key": false,
  "planning_enabled": true,
  "max_turn_calls": 5
}
```

- `api_base`、`model`：字符串，会去掉首尾空白；每次应传完整当前值，省略会被赋为空串，不是保留旧值。
- `api_key`：空串/省略保留已有密钥；`clear_api_key: true` 显式清除。不能同时提交非空密钥与清除标志。
- `planning_enabled`：可选布尔值，省略或 null 保留旧值。
- `max_turn_calls`：可选整数，1–12，省略或 null 保留旧值，默认 5。
- 不接受 `thinking_mode`、模式选择等额外字段。

响应：

```json
{"success": true, "message": "模型配置已更新"}
```

副作用：默认网页入口先写作品根 `.model-config.json`，成功后更新内存，下一轮生效；进行中的回合使用原配置快照。配置跨作品共用，重启优先恢复完整本地设置（包括清除密钥），无文件才读环境/默认值，首次启动不自动写空配置。Windows 密钥用当前用户 DPAPI 保护，其他系统文件仅所有者可读写；不回传、不进浏览器缓存、剧情日志或 Git。改变地址或模型会清除已有 thinking 能力设置。不调用模型验证连通性。旧嵌入调用方只有显式启用本地持久化后才落盘。

保存失败返回 500，旧设置保持。原子替换结果未知返回 503 和 `config_save_unknown:true`，当前进程保留旧设置并拒绝继续保存配置，需重启读回确认；不返回 `commit_unknown`，也不标记故事日志损坏。损坏或无法解密的配置文件在启动时拒绝加载并保留原件。

错误：400（JSON、未知字段、密钥设置冲突、调用次数越界等）。请求体上限 16 KiB；此接口的超限解析错误也映射为 400。

## 4. 角色卡与故事回合

### POST /api/card/upload

前置条件：当前作品已打开且不在生成中。使用 multipart 表单：

| 字段 | 必填 | 含义 |
| --- | --- | --- |
| `card` | 是 | JSON 或带角色卡元数据的 PNG 文件 |
| `project_id` | 是 | 当前作品 ID |
| `story_id` | 是 | 当前 `memory.story_id`，包括尚无卡片时的 empty 身份 |
| `expected_turn_id` | 是 | 非负整数，当前回合编号 |

PowerShell 中可使用 `curl.exe`（替换占位符）：

```powershell
curl.exe -X POST http://127.0.0.1:8080/api/card/upload -F "card=@examples/old-house.json" -F "project_id=<project_id>" -F "story_id=<story_id>" -F "expected_turn_id=0"
```

成功响应结构：

```json
{"success": true, "card": {"name": "柳寒衣"}, "memory": {"story_id": "<new_story_id>", "turn_id": 0}}
```

上例的 `card`、`memory` **仅展示关键字段**；完整结构见第 7 节与 `/api/session`。副作用：创建新故事 ID，清空当前回合、状态、摘要和计划；作品创作资料保留；内嵌世界书会导入作品库。不会调用模型。

错误：400（表单/文件字段/回合编号无效），409（作品、故事、回合已变化或生成忙碌），422（角色卡解析/加载等未单独映射的失败），500（读取文件失败），503/507（见第 8 节）。实现按 16 MiB 解析 multipart，并最多读取文件前 16 MiB；`ParseMultipartForm` 的数值是内存阈值，不能据此假定整个上传具有统一 413 硬上限响应。

换卡没有独立 request_id。响应丢失先 GET 会话核对新故事，不要直接重复上传。

### POST /api/action

前置条件：已有角色卡、可写存档、模型配置完整。请求：

```json
{
  "action": "我推开酒馆的门。",
  "request_id": "action-001",
  "story_id": "<story_id>",
  "expected_turn_id": 0
}
```

| 字段 | 必填 | 限制 |
| --- | --- | --- |
| `action` | 是 | 去掉首尾空白后非空、有效 UTF-8、最多 2000 Unicode 字符 |
| `request_id` | 是 | 非空白、有效 UTF-8、最多 128 字节；重试保持原值和原行动 |
| `story_id` | 是 | 非空、最多 128 字节，与当前故事一致 |
| `expected_turn_id` | 建议始终提供 | 可省略；提供时新行动必须等于当前回合编号 |
| `roleplay_as` | 可选 | 指定本轮扮演的角色名，最多 512 个 Unicode 字符，单行。省略或空字符串表示世界模式 |
| `target_chars` | 可选 | 1–8000 的整数，作为本轮正文长度参考，不保证模型输出精确字数；网页默认 2000。省略保持旧客户端行为 |

成功响应示例（`budget` 仅展示关键字段，其完整字段见第 7 节）：

```json
{
  "success": true,
  "story_id": "<story_id>",
  "turn": {
    "id": 1,
    "request_id": "action-001",
    "player_input": "我推开酒馆的门。",
    "model_output": "木门轻响，柜台后的老板抬起头来。",
    "matched_lore": [],
    "budget": {"action_runes": 8, "total_runes": 500},
    "execution": {"mode": "agent", "model_calls": 1}
  }
}
```

副作用：同步等待上下文组装、按需摘要、Agent 调用和校验；成功回合在 SQLite 事务提交后返回。不会创建任务平台任务。总行动期限 360 秒，单次上游 HTTP 最多 120 秒；回合模型调用预算默认 5，按需摘要至多额外一次。客户端超时宜留出余量。

摘要独立使用 4096 token 输出预算，保存正文最多 1600 字符，沿用用户模型/thinking 设置。摘要输出截断或超长时，若旧摘要加待摘要原文内容不超过 20000 字符且完整实际阶段上下文不超过 100000 字符，可沿用旧检查点并附上全部未摘要原文继续；不采用残缺摘要、不前移 covered_turn，也不增加自动摘要调用。其他接口错误/取消不回退，容量不足明确失败。

原生 submit_interactive_turn 的每条 state_changes 可附 `evidence`（1–240 字符，本轮已保留正文中的连续原句），用于规范字段名与正文指代/归纳的出处对应；无此字段走原字面检查。evidence 只记录在工具参数诊断，规范 Change 保持原结构。它不构成程序对自然语言语义的证明。状态补交按 kind/key/actor 合并本轮提案，省略不能删除已解析且有效变化的提案，累计最多 32 个地址；修正值或出处，不能通过省略/改回旧值来消除待办。首次同值写入等无效增量不形成保留提案。

幂等范围是**当前故事内**的 `request_id`。同 ID 同规范化行动、角色名与字数参考返回原回合；任一不同返回 409。提供字数参考的回合带有 `turn.target_chars`，角色扮演回合带有 `turn.roleplay_as`。已提交重试先查原回合，因此旧 `expected_turn_id` 不阻止返回原结果。故事已改变则拒绝旧请求。

错误：400（空行动、超长/缺少标识、无卡片），409（故事/回合/请求冲突、已有生成），413（请求体超过 16 KiB），503（模型未配置、库关闭、写入未知），507（存档/作品容量满），500（上游 HTTP 失败、工具响应不合格、调用预算耗尽等其他失败）。上游 429 不直接透传为本接口 429，内部可在预算内等候重试一次，最终失败走错误映射。

网络失败后：先 GET 会话，在 history 按原 request_id 查找；若当前故事未变且尚未确认，保留原 ID、原行动、原版本重试。若 `commit_unknown` 或 `recovery_required` 为 true，先恢复服务再读回。失败候选不发布，但此前成功提交的摘要检查点可能保留。

#### 流式表示（Accept: text/event-stream）

同一请求体加 `Accept: text/event-stream`，服务返回 `Content-Type: text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`Vary: Accept` 并持续 Flush。不传此 Accept 或显式 `q=0` 保留上述 JSON 行为。浏览器使用 fetch + ReadableStream；不是 EventSource GET 接口。

准入前的参数、故事/回合、busy、模型配置、库关闭等错误仍返回非 2xx JSON。accepted 后错误只能通过 failed 发送；HTTP 200、工具 ready=true 和 EOF 都不能证明已保存。断开会取消本次上游调用，没有后台任务或事件回放。

```text
event: text_delta
data: {"type":"text_delta","story_id":"story-A","request_id":"action-001","execution_id":"exec-unique","seq":3,"model_call":1,"data":{"delta":"柳寒衣接过","call_id":"","tool_index":0}}

```

每个事件都含 type、story_id、request_id、execution_id、递增 seq、model_call 和 data。model_call=0 表示模型调用前；重试可以产生新 execution_id。序号仅供排除旧流，不是恢复游标。

| type | data | 处理 |
| --- | --- | --- |
| accepted | replayed | 通过准入；replayed=true 表示返回原回合，无模型调用 |
| phase | name、message | preparing / summarizing / generating / retrieving / validating / saving |
| thinking_delta | delta | 仅显示接口公开内容，按 model_call 分区 |
| context_ready | entries_scanned、matched、used、omitted、names | 模型调用前的世界书检索统计；预览最多 5 个名称，每名最多 120 字符。`used` 保留实际注入数 |
| text_delta | delta | 尚未保存的正文；多次响应间按段落连接 |
| tool_call | call_id、tool_index、name | 工具开始/身份更新；model_call + tool_index 关联晚到的 provider ID |
| tool_args_delta | call_id、tool_index、delta | 参数预览，不能执行半截 JSON |
| tool_result | 提交：call_id、tool_index、ready、module_status，可选 retry_modules / retry_sections / pending_state_changes / diagnostics；查阅：call_id、tool_index、kind=lore、ok、names、count、error | pending_state_changes 为至多 32 个 kind/key/actor 保留地址；回执均不代表存档成功。查阅事件只推送有界状态和名称，正文保存在工具响应及最终读取记录中 |
| preview_truncated | channel、message | text / thinking / tool_args 预览达到限制，完整协议仍受响应总量限制 |
| heartbeat | phase | 默认每 10 秒发送，等待期间不伪造正文 |
| committed | turn、turn_id、replayed，可选 turn_compact | SQLite 事务提交成功或同 ID 原结果；必须读回 session 对齐 |
| failed | error、status、commit_unknown、recovery_required | 业务码沿用 400/409/422/500/503/507。读回确认后，明确未保存的行动回到可编辑草稿，结果未知的行动保留原请求回查 |

完整 committed.data 超过 60 KiB 时，turn 只含 id/request_id，turn_compact=true；完整回合从 GET session 获取。failed.error 最多 4096 字符。每次流最多一个终态；终态发送失败不会回滚已写日志。提前 EOF、解析错误、身份/序号不符均回查原 request_id；不能自动用新 ID 重发。

状态模块显示 accepted 后，后续工具补交可省略 state_changes，或传空数组确认保留已接受的变化。非空重复提交仍拒绝，空数组不会清除已接受或待修正的提案。

资源边界：64 个排队事件、累计 256 KiB，单事件 64 KiB；写入/Flush 默认 5 秒，行动期限 360 秒。上游 SSE 每响应累计读取 8 MiB，单事件按行内容与换行累计 1 MiB，组装后的正文、公开思考及工具字段合计 1 MiB；重复协议元数据消耗读取和事件预算，工具 ID/type 同值重复不增加组装预算。非流式 JSON 每响应累计读取 1 MiB。单行动思考和工具参数各最多显示 64 KiB。正文预览最多 32000 UTF-8 字节，最终正文仍受 8000 字符限制。DeepSeek 型本轮工具补交保留完整 reasoning_content；新回合额外将有界过程副本保存在可选 trace 内供只读回看，不进入后续行动上下文或浏览器缓存。上游在同次请求返回合法 application/json 时明确提示“该接口未流式输出”；拒绝 stream 时不暗中重发非流式请求。

新保存 Turn 可含 `trace`，版本 1：`model`、`planning_enabled`、`entries_scanned`、`lore_query` 及其截断标记，`calls` 按真实调用顺序排列。调用含 `kind`（summary/turn）、`index`（摘要 0，回合 1–12）、`request`（实际发送的 JSON 正文）、`thinking`（接口公开字段）、`response`、`outcome`、`tools`（id/name/arguments/result）及各文本截断标记。不记录鉴权头、密钥、接口地址。请求合计 256 KiB、思考/工具参数各 64 KiB、校验回执 16 KiB、响应正文/检索查询各 32 KiB，均按 UTF-8 字节截断；序列化 trace 至多 4 MiB。trace 和正文同事件提交，候选失败不发布；旧 Turn 没有此字段，旧签名保持。没有 trace 或没有公开思考须区分显示，不能用新模型补造旧记录。

#### Agent 原生世界书工具

这是模型协议中的两个只读工具，不是新增 HTTP 接口。只操作当前回合已加载的绑定书快照，禁用条目不提供给模型；可在正文前调用，开始正文或提交后拒绝查阅。每次响应仍只允许一个工具，查阅共用回合模型调用预算与行动期限，没有额外检索模型。

- `list_lore_items`：`keywords` 数组（最多 8 个，每个 1–120 字符）、`match=any|all`（默认 any）、`detail=index|full`（默认 index）、`limit`（默认 10，最多 20；full 最多实际返回 5 条）、`offset`（默认 0）。字面子串匹配 ID、名称、主/次关键词与正文，忽略大小写，保留来源顺序。full 必须带关键词。
- `read_lore_items`：`ids` 或 `names` 二选一（1–5 个），已知唯一名字可直接读；歧义返回 `ambiguous`，按 ID 消歧。ID 如 `entry-000001`，仅在当前快照有效，不是编辑器条目 ID。`offset` 和 `length` 是每条正文的 Unicode 字符偏移与长度，默认 0/6000；length 最多 6000。空正文可读，非空正文的偏移必须小于总长。

响应为 `{ok,items,total,next_offset?,missing?,ambiguous?,error?}`。items 有 id/name/total_runes，目录可带 keys/name_truncated，正文可带 content/offset/truncated/next_offset；未返回 content 的空正文以 total_runes=0 表示。顶层 next_offset 翻目录页，条目 next_offset 续正文。部分成功返回已读项和缺失/歧义/容量说明，ok=true 不表示全部请求项已读完整。每次结果最多 12000 字符、主动正文累计 20000 字符，JSON 保持完整；达到容量可能提前分页或只返回部分条目。不要把目录当正文或把截断页当完整设定。

Turn.matched_lore 记录本轮注入的常驻条目（`source=always_on`）、关键词召回结果和实际主动读取片段。主动项增加可选 `entry_id/source=agent_read/offset/total_runes`；content 是实际发给模型的原文片段，重复相同片段不重复存储。budget 增加可选 `agent_lore_runes`（主动正文发送字符数，含重读）、`agent_lore_entries`（主动读取不同 ID 数）、`lore_catalog_runes`；原 lore 统计仍表示初始自动召回。trace.tools 记录两个工具的参数和返回结果，仍受原 trace 字节上限，截断诊断不改变实际工具响应。新字段不进入旧日志的签名字节。

### GET /api/project/character 与 PUT /api/project/character

GET 查询参数为当前 `project_id`、`story_id`，返回 `{project_id, story_id, expected_turn_id, revision, fields}`。`fields` 是完整 `name`、`description`、`personality`、`scenario`、`system_prompt`，不返回截短摘要。PUT 提交同一结构，版本取自 GET，五个字段为完整替换；未开放的原卡字段、开场、世界书、剧情保持。日志追加 character 事件，事务提交后更新有效角色。400 为格式/字段无效，409 为旧身份/回合/日志版本或忙，507 为日志容量已满，503 且 `commit_unknown` 为写入结果未知。相同字段确认重试不追加事件；失败客户端只在同作品/故事精确读回全部字段一致时确认保存，否则保留草稿。

### 故事状态模板与字段值

`GET /api/story/state-schema` 和 `GET /api/story/state-value` 均以当前 `project_id`、`story_id` 为查询参数。响应包含这两个 ID、`expected_turn_id`、字符串版本 `revision`，以及相应的 `schema` 或 `state`。

保存时原样带回四个身份与版本字段。`PUT /api/story/state-schema` 另附完整的 `schema`，请求体上限 64 KiB。`PUT /api/story/state-value` 另附单个 `change`，不要回传整个 `state`，请求体上限 32 KiB。成功后返回更新后的文档。版本冲突时请重新读取。字段结构和校验见[状态模板接口](../internal/studio/state_schema_http.go)与[状态值接口](../internal/studio/state_value_http.go)。

### DELETE /api/project

请求包含 `project_id`、`story_id`、`revision`、`expected_turn_id`，必须与当前打开作品、故事、资料和回合版本一致。拒绝生成中及存档恢复状态。服务先选中有效替代作品，再将原目录移动到作品根 `.trash/<作品ID>/`；无其他作品时先建立空白「新作品」。200 返回替代作品的 ProjectSnapshot，客户端继续读取 session/catalog 确认。已回收的同 ID/revision 再次请求只读返回当前作品，不新建或再次切换；旧创建请求不能复活已回收 ID。400 为缺失/非法参数，409 为版本/故事/忙冲突，503 且 `commit_unknown` 为结果未知，需重启读回。切换与移动是两个提交边界，失败可能已切换，不能仅凭 HTTP 错误推断原目录仍在；通过目录读回确认。

### POST /api/branches

已加载角色卡的作品在 `GET /api/session` 返回 `branch_revision`（十进制字符串）和 `branches`。每项含 `id`、`name`、可选 `parent_id`、`fork_turn` 和 `turn_count`。当前线由 `memory.story_id` 指示。各标签页共用当前选择。

请求必填 `project_id`、`story_id`、`revision`（读取的 `branch_revision`）和 `op`。`fork` 另填 `name` 与 `turn`（0 代表开场，正数代表该回合结束），成功后进入新线。`switch` 和 `delete` 另填目标 `id`，`rename` 另填 `id` 和 `name`。不可删除主线、当前线及存在子线的分支。名称去除首尾空白后须唯一，长度 1 至 40 个字符，最多 128 条线。

成功返回 `{"success":true}`，再读取会话。400 表示操作或参数无效，409 表示生成中、作品、故事或日志版本冲突。响应丢失应先读回会话，503 带 `commit_unknown` 时重启服务检查。换卡或重开会重置整棵树，导出聊天上下文只包含当前路径。

### POST /api/restart

可选 `opening_id` 从 `session.card.openings` 选择叙事开场，例如 `alt-2`。提交时携带当前 `project_id` 和 `story_id`（无作品嵌入调用只需 `story_id`），创建新故事并保存选择；省略则沿用当前开场。未知或被过滤的开场返回 400，旧故事身份返回 409，均不改变当前故事。读回 session 获取新故事与选择。`CardSummary` 新增 `openings`（id/title/content）、`opening_id`、可选 `opening_notice`；`first_message` 是清理后的所选正文。原始卡不变，不执行 HTML 或脚本。

请求：

```json
{"project_id": "<project_id>", "story_id": "<story_id>"}
```

响应（memory 仅展示关键字段）：

```json
{"success": true, "message": "故事已重开", "memory": {"story_id": "<new_story_id>", "turn_id": 0}}
```

副作用：保留角色卡、世界书绑定、作品资料；创建新故事 ID，清空当前回合、状态、摘要与计划，不调用模型。没有独立 request_id；响应丢失先读取会话，旧 story_id 重发应发生冲突。

错误：400（无卡片、JSON 无效），409（作品/故事已变、正在生成），503/507（存档与作品存储问题）。请求体使用作品 JSON 解析器，上限为 4 MiB + 4096 字节，超限映射 400。

## 5. 作品管理

### GET /api/project/context 与 POST /api/project/context

GET 查询参数为当前 `project_id`、`story_id`、作品 `revision` 和已保存回合数 `turn`。成功返回不缓存的 `story-context/v1` JSON 附件。原样保留文件，`sha256` 校验 `data` 的原始 JSON 字节。

POST 查询参数为当前 `project_id` 和新作品 `id`（`p_` 加 32 位小写十六进制随机数）。请求体直接传完整 JSON 文件。成功返回 201 和新作品的 `id`、`title`，当前选择保持不变。响应丢失后按新 ID 查作品列表，重用已存在或已回收 ID 返回 409。单次文件上限 128 MiB，超出返回 413。格式、校验或内容错误返回 400，版本冲突、正在生成或正在传输返回 409。其他存档限制不变。

### GET /api/projects

无参数。请求：`GET /api/projects`。响应：

```json
{"current_id": "p_11111111111111111111111111111111", "items": [{"id": "p_11111111111111111111111111111111", "title": "我的作品"}]}
```

### POST /api/projects

请求：

```json
{"id": "p_22222222222222222222222222222222", "title": "北境来信", "current_project_id": "p_11111111111111111111111111111111"}
```

三个字段均应提供：`id` 为客户端生成的固定新作品 ID，`title` 去掉首尾空白后非空且最多 120 字符，`current_project_id` 必须等于当前作品。返回 Document：

```json
{"id": "p_22222222222222222222222222222222", "title": "北境来信", "description": "", "outline": "", "characters": [], "chapters": [], "revision": "<revision>"}
```

创建后**不自动切换**，需要调用 open。相同 ID 和相同初始标题重复创建返回已有文档，即使该作品后来改名；相同 ID 不同初始标题返回 409。响应丢失先查询目录并沿用原 ID，不要换 ID 重建。

### GET /api/project

无参数，读取当前作品，不接受通过查询参数选择另一作品。请求：`GET /api/project`。返回 ProjectSnapshot：

```json
{
  "id": "p_11111111111111111111111111111111",
  "title": "我的作品",
  "description": "",
  "outline": "",
  "characters": [],
  "chapters": [],
  "revision": "<revision>",
  "primary_character": null,
  "world_book_id": "",
  "memory": {
    "recovery_required": false, "persistent": true,
    "story_id": "empty:p_11111111111111111111111111111111",
    "turn_id": 0, "busy": false,
    "state": {"inventory": null, "relations": null, "goals": null, "knowledge": null, "source_turns": null},
    "summary": {"covered_turn": 0, "text": ""}
  }
}
```

Document 字段平铺在响应顶层，没有 `document` 或 `fields` 包装。`primary_character` 加载后是 CardSummary。

### PUT /api/project

先 GET 获取 revision，再提交完整 fields：

```json
{
  "project_id": "<project_id>",
  "revision": "<revision>",
  "fields": {
    "title": "北境来信",
    "description": "一段寻找失踪信使的旅程。",
    "outline": "## 开端\n旅人在北门收到一封信。",
    "characters": [{"name": "守卫", "description": "负责北门的老兵。"}],
    "chapters": [{"id": "chapter-1", "title": "来信", "content": "手写章节正文。"}],
    "skills": [{"id": "skill-lore", "name": "细腻克制", "description": "注重人物感受的叙事风格", "content": "语言简洁克制，通过细节呈现人物情绪。", "enabled": true}]
  }
}
```

响应与 GET `/api/project` 的 ProjectSnapshot 相同，包含更新后的字段和 revision。非空 skills 列表平铺在响应中。为兼容旧客户端，省略 skills 或提交 null 时保留已保存的 Skill，显式空数组清空列表。其他字段缺省仍按零值覆盖或校验，完整 fields 保存需要带回这些字段。

限制：标题必填 120 字符，简介 2000，大纲 20000；其他人物最多 16 个，姓名非空且唯一、120 字符，设定 4000；章节最多 100 章，ID 非空且唯一、80 字符，标题非空 120 字符，正文 100000。作品元数据最多 4 MiB，作品最多 100 个。字符限制均按 Unicode 字符计算。

Skill 每作品最多 16 项，id 非空且唯一、最多 80 字符，name 和 content 必填；文本不设单独字数限制，受作品元数据容量约束。enabled 选择是否进入 Agent 提示。已启用项按保存顺序完整注入下一次新行动，独立于作品背景 3000 字符截断，仍受阶段上下文总量约束。加载 Skill 全文使用已有正文请求，摘要有独立提示。实际请求可在回合 trace 中查看。

副作用：保存创作资料，不改已发生的回合。简介、大纲、其他人物可进入后续生成上下文；手写章节不进入互动上下文，也不成为剧情事实。

版本冲突为 409。字段与当前已存值完全一致时，实现可直接返回成功；其余更改要求 revision 匹配。响应丢失先 GET 比较保存结果，保留未保存草稿，不盲目用新 revision 覆盖。

### POST /api/project/open

请求：

```json
{"project_id": "p_22222222222222222222222222222222", "expected_project_id": "p_11111111111111111111111111111111"}
```

两者均应提供。响应为目标作品的 ProjectSnapshot，结构同 GET `/api/project`。副作用：切换当前作品，恢复其角色、故事日志、私有世界书；模型配置仍使用当前工作区共用的配置。

打开已是当前的作品可返回当前快照。响应丢失先 GET `/api/projects` 检查 current_id，不能盲改 expected_project_id 重试，否则可能覆盖其他标签页的选择。

### GET /api/project/worldbooks

无参数。请求：`GET /api/project/worldbooks`。返回可导入的**公共库**目录：

```json
{"books": [{"book_id": "<book_id>", "name": "北境设定", "entry_count": 2}]}
```

### POST /api/project/worldbook

请求：

```json
{"project_id": "<project_id>", "book_id": "<book_id>"}
```

前置条件：当前作品已加载角色卡，book_id 来自公共库目录。响应为 ProjectSnapshot，结构同 GET `/api/project`，`world_book_id` 为绑定书 ID。

副作用：将公共书复制到作品私有库并绑定；保留当前 story_id、回合、状态、摘要和计划，不调用模型。响应丢失后先读当前作品与世界书，确认实际绑定结果。

本节共用错误：400（标识、资料或 JSON 无效），404（作品/文件不存在），409（当前作品变化、版本冲突、创建身份冲突、生成忙碌），503（库关闭、提交未知），507（作品/备份容量），其他失败 500。绑定接口的“未加载角色卡”等未专门映射错误当前落到 500，不要假定所有无卡错误都为 400。

本节 JSON 写请求上限统一为 4 MiB + 4096 字节；解码/超限失败返回 400。纯 GET 不受 JSON 请求体规则影响。

## 6. 世界书目录、分页与条目编辑

### 通用定位参数

世界书读接口使用查询参数，写接口使用顶层 JSON 字段：

| 参数 | 必填 | 含义 |
| --- | --- | --- |
| `story_id` | 是 | 当前 memory.story_id，避免跨故事读写 |
| `scope` | 可选 | 省略或 `current`：当前绑定书；`library`：当前作品私有世界书库 |
| `book_id` | 视 scope | current 下可省略，提供时必须与绑定书一致；library 下必须为合法书 ID |

`library` **不是公共导入库**；公共书目录走 `/api/project/worldbooks`。book_id 应原样使用目录返回值，不接受任意文件路径。GET 不改变绑定，保存书条目也不会切换编辑目标为当前绑定书。

### GET /api/worldbooks

请求示例：`GET /api/worldbooks?story_id=<story_id>`。只需 story_id，不需 scope/book_id。响应：

```json
{"story_id": "<story_id>", "books": [{"book_id": "<book_id>", "name": "北境设定", "entry_count": 2, "scope": "library", "current": true}]}
```

`current` 标记是否正在绑定；目录项自带的 scope 可用于后续定位。

### GET /api/worldbook

请求示例：`GET /api/worldbook?story_id=<story_id>&scope=current&offset=0&limit=30&q=酒馆`。

除通用定位参数外：`offset` 为非负整数、默认 0；`limit` 为 1–100、默认 30；`q` 可省略，最多 200 Unicode 字符。搜索名称、主/次触发词、正文，不区分大小写，按子串匹配。查询参数须做 URL 编码。

响应：

```json
{
  "book_id": "<book_id>", "name": "北境设定", "entry_count": 2,
  "total": 1, "offset": 0, "limit": 30,
  "entries": [{"id": "<entry_id>", "index": 0, "name": "酒馆", "keys": ["酒馆"], "key_count": 1, "enabled": true, "preview": "酒馆位于北门附近。"}]
}
```

`entry_count` 为全书条目数，`total` 为筛选匹配数，`entries` 为本页。列表 keys 最多展示 3 个、单个最多 80 字符，name 最多 120、preview 最多 140，超长附省略号。编辑前必须读取完整条目，不能把预览直接保存为全文。

### GET /api/worldbook/entries/{index}

请求示例：`GET /api/worldbook/entries/0?story_id=<story_id>&scope=current`。index 为从 0 开始的原始条目索引，不能用搜索结果中的行号代替。

返回完整 Entry：

```json
{
  "id": "<entry_id>", "index": 0, "revision": "<revision>",
  "name": "酒馆", "keys": ["酒馆"], "secondary_keys": [],
  "enabled": true, "content": "酒馆位于北门附近。"
}
```

新增来源的条目还可含 `request_id`。`enabled` 允许 true/false/null（null 表示未显式指定）；触发词列表可为 null，无词时建议传 `[]`。

### PUT /api/worldbook/entries/{index}

请求示例：`PUT /api/worldbook/entries/0`，JSON：

```json
{
  "story_id": "<story_id>", "scope": "current", "book_id": "",
  "revision": "<revision>",
  "name": "酒馆", "keys": ["酒馆", "北门"], "secondary_keys": [],
  "enabled": true, "content": "酒馆位于北门附近，老板叫老林。"
}
```

必须提供五个完整条目字段：`name`、`keys`、`secondary_keys`、`enabled`、`content`；name/content 不能为 null。可选布尔字段 `constant` 控制常驻，省略保留当前设置。revision 必须为读取所得的 64 位十六进制字符串。不要发送响应中的 `id`、`index`、`request_id`，它们不属于保存请求字段。

响应为更新后的完整 Entry，与 GET 单条结构相同。副作用：保存设定，下轮生成读取；不追改历史剧情。修改当前绑定书还会刷新角色卡显示元数据。

内容已完全一致时可成功返回当前条目；否则版本不符返回 409。响应丢失或 save_unknown 时先 GET 原条目核对，不能直接丢弃草稿或覆盖新版本。

### POST /api/worldbook/entries

前置条件：定位到已有的书；本接口不创建世界书。请求：

```json
{
  "story_id": "<story_id>", "scope": "current", "book_id": "",
  "request_id": "entry-create-001",
  "name": "北门守卫", "keys": ["守卫"], "secondary_keys": [],
  "enabled": true, "content": "守卫知道北门暗道。"
}
```

五个条目字段均须提供，name/content 必须非空白。可另传 `constant: true` 创建常驻条目。request_id 必填，为 1–128 个 ASCII 字母、数字、`-` 或 `_`。不接受 revision。响应为完整 Entry，例如：

```json
{
  "id": "<entry_id>", "index": 2, "revision": "<revision>", "request_id": "entry-create-001",
  "name": "北门守卫", "keys": ["守卫"], "secondary_keys": [],
  "enabled": true, "content": "守卫知道北门暗道。"
}
```

副作用：在原条目之后新增；不会自动绑定另一书，不调用模型。同一书内同 request_id 和相同初始字段返回已建条目的**当前值**；即使条目后来被编辑，也不覆盖后续修改。同 ID 不同初始字段返回 409；`null` 与 `[]` 等表示应随原请求完整保留，避免重试比较不同。

响应丢失先调用下面的只读查询；未确认前保留原 request_id 和初始字段，必要时沿用原请求重试，不能换 ID 再新增。

### GET /api/worldbook/entry-requests/{request_id}

请求示例：`GET /api/worldbook/entry-requests/entry-create-001?story_id=<story_id>&scope=current`。

路径 request_id 使用与新增相同的格式；查询参数为通用定位参数。成功返回与新增相同结构的完整 Entry（当前值）；无创建记录为 404。查询只读，无模型调用或写入副作用。404 本身不能证明另一条仍在执行的请求不会随后提交；重试必须沿用原创建身份。

本节共用错误：400（参数、分页、完整字段、revision 或新增身份无效），404（无绑定书、文件/条目/新增记录不存在），409（故事已变、版本冲突、生成忙碌或书级保存锁忙碌），413（PUT/POST 请求体超过 8 MiB 或读取失败），503（save_unknown、commit_unknown、库关闭），507（世界书/备份容量满），其他失败 500。

容量：最多 10000 条，整书可编辑内容与清单受 16 MiB 边界约束，条目编码另有头部/正文容量检查；参见 [世界书存储说明](worldbook-markdown.md)。不提供删除条目或独立世界书上传接口。

## 7. 响应对象字段速查

本节补充示例中为便于阅读而省略的嵌套字段；字段名以实际 JSON 为准。

| 对象 | 字段与含义 |
| --- | --- |
| CardSummary | `file_name`、`name`、`spec`、`spec_version`；`description_preview`、`description_runes`；`first_message`、`first_message_runes`、`first_message_bytes`；`world_book_name`、`world_book_entries`；`warnings`（code/message 及可选 path）、`unsupported_scripts`（字符串数组） |
| MemoryStatus | `recovery_required`、`persistent`、`story_id`、`turn_id`、`busy`、`state`、`summary`、可选 `plan` |
| State | 可选 `location`（字符串）；`inventory`、`relations`、`goals` 为字符串映射；`knowledge` 仅供旧记录兼容；`source_turns` 为字符串键 → 来源回合编号 |
| Summary | `covered_turn` 为已摘要覆盖到的回合编号；`text` 为摘要正文 |
| Turn | `id`、可选 `request_id`、`player_input`、`model_output`、`matched_lore`、`budget`；可选 `state_changes`、`plan`、`execution`、`trace`（有界请求/公开思考/工具诊断，见第 4 节）、旧日志兼容 `director` |
| Change | `kind`、可选 `key`、`value`、可选 `actor`、可选 `source_turn`；来源回合由程序赋值 |
| MatchedLore | `name`、`matched_keys`、`content`、`byte_length`、`rune_length`；主动读取可选 `entry_id`、`source=agent_read`、`offset`、`total_runes`（见第 4 节） |
| TurnExecution | `mode`（当前生成是 agent）、`model_calls`（回合 Agent 调用数，摘要另计） |

`turn.plan` 表示该回合提交的可选计划更新；`memory.plan` 是当前完整计划。计划是未来创作指导，不是已经发生的剧情。

ContextBudget 的数值按字符统计，不是精确 token 数：

| 字段 | 含义 |
| --- | --- |
| `system_prompt_runes`、`character_runes`、`character_truncated` | 系统提示、角色字符量及角色是否截断 |
| `first_message_runes`、`first_message_total_runes`、`first_message_truncated` | 实际纳入/原始开场白字符量与截断标志 |
| `lore_runes`、`lore_entries_matched`、`lore_entries_used`、`lore_omitted_count` | 初始世界书自动召回字符量、匹配/使用/省略条目数 |
| 可选 `lore_catalog_runes`、`agent_lore_runes`、`agent_lore_entries` | 初始目录字符量、主动读取正文发送字符量（含重读）、主动读取不同条目 ID 数 |
| `history_turns`、`history_runes` | 纳入近期历史的回合数与字符量 |
| 可选 `state_runes`、`summary_runes` | 状态与摘要字符量 |
| 可选 `pending_history_runes` | 摘要暂缓时完整待摘要原文上下文字符量（包含结构包装）；不表示摘要覆盖号前移 |
| `action_runes`、`total_runes` | 行动与上下文总字符量 |
| 可选 `director_plan_runes`、`director_check_runes` | 旧命名预算字段，不能据此推断当前存在旧 director 生成流程 |

旧存档可能含 `director`：intent、goal、checked、revisions，以及可选 pending_outcomes/npc_reactions/lore/threads。当前接口只保留历史读取兼容，不接受指定旧生成模式。

## 8. 错误处理与重试总表

| HTTP 状态 | 当前含义 | 调用方处理 |
| --- | --- | --- |
| 400 | 参数、格式或内容限制不满足；部分解析器超限也返回 400 | 按具体接口修正请求，不盲重试 |
| 404 | 作品/书/条目/创建记录不存在 | 核对当前作品、scope、book_id、index 和 request_id |
| 409 | 身份/版本/幂等冲突，或生成/保存忙碌 | 读回最新状态、保留草稿；忙碌结束后可沿原请求重试，版本冲突须先核对 |
| 413 | 行动或世界书写请求超过对应请求体上限；世界书也用于读取失败 | 缩减请求并检查格式，不改变逻辑写入身份来规避 |
| 422 | 角色卡解析或加载失败，或整轮上下文超过容量 | 检查错误说明。整轮上下文超限时可精简设定，再发送原草稿。 |
| 500 | 模型调用/校验、文件操作等未专门映射的失败 | 结合接口回查是否写入，不能只凭状态断言无副作用 |
| 503 | 模型未配置、库关闭或写入结果未知 | 优先检查 commit_unknown/save_unknown；配置的 config_save_unknown 按第 3 节重启确认 |
| 507 | 存档、作品、世界书或备份达到容量限制 | 停止写入，保留数据并处理容量问题，不持续自动重试 |

路由未匹配、方法不允许等还可能由 Go 标准路由器返回 404/405，通常是文本响应，不保证上述 JSON 错误格式。JSON 错误字符串用于解释，当前没有稳定的独立机器业务码。

建议联调顺序：GET session → 选择/创建并打开作品 → 上传角色卡 → POST config → GET session 取 story_id/turn_id → POST action → GET session 核对 history。保存作品与条目均先 GET 取 revision。

## 9. 源码与维护

- [路由、会话、模型配置与行动 HTTP](../internal/studio/server.go)
- [行动校验、查重与提交](../internal/studio/memory.go)
- [作品 HTTP](../internal/studio/project_http.go)、[作品 Service](../internal/studio/project.go)、[作品字段与限制](../internal/project/types.go)
- [世界书 HTTP](../internal/studio/worldbook_http.go)、[新增/查询 HTTP](../internal/studio/worldbook_create_http.go)、[条目结构与版本](../internal/worldbook/editor.go)
- [会话/角色结构](../internal/studio/types.go)、[回合/状态结构](../internal/storymemory/types.go)
- 契约测试参考：`internal/studio/memory_server_test.go`、`project_test.go`、`project_context_test.go`、`worldbook_editor_test.go`、`worldbook_create_test.go`。

新增路由、修改 JSON 字段、错误映射、幂等或版本规则时，应同时更新本文。系统语义以 [项目设计](design.md) 为准，运行方式见 [Lore 使用](studio.md)，实现与验收边界见 [实施地图](implementation.md)。本文为 Markdown 手册，尚无 Swagger/OpenAPI 交互页面。
