# events：进度推送、审计日志、事件钩子

## 做什么

需求 F1-12、T-08（02 号第七节、第十节）：

- **进度推送**：把任务进度、任务完成、危险改动等待确认/已恢复、提醒推送给所有打开的网页（给 `/api/events` 用）。
  每个订阅者一个 64 条的缓冲通道，发送永远不阻塞：某个网页卡住、通道满了，就丢掉它最旧的一条再放新的，绝不拖慢面板其他部分。
  同时最多 32 个订阅者，超出返回 `core.conflict`。取消订阅后通道关闭，重复取消不出错。
- **审计日志**：写进 `core_audit` 表（001 建好的表，不改表），时间存 UTC；所有文字字段先打码，再限制在 512 个字符以内（超出截断并注明“…（已截断）”）；
  IP 用 `net/netip` 解析并规范化（`::ffff:192.0.2.1` 转回 `192.0.2.1`），可以为空，格式不对返回 `core.invalid_argument` 且不写入。
- **事件钩子**：进程内的 4 个标准钩子，模块之间靠它联动而不用互相导入。只认这 4 个名字，其他名字一律返回 `events.unknown_hook`。

所有发给网页、写进数据库、写进日志的文字都先经过 `secret.Redact`（宪法第 23 条）。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Event` | 一条推送事件，JSON 字段 `type`、`task_id`、`module`、`message`、`time`，可选 `ok`、`error`、`seconds`、`reason` |
| `TypeTaskProgress` 等 5 个常量 | 事件类型：`task.progress`、`task.done`、`guard.pending`、`guard.reverted`、`alert` |
| `BufferSize`、`MaxSubscribers` | 每个订阅者的缓冲条数（64）、订阅者上限（32） |
| `NewHub(日志器)` | 创建推送中心；日志器为空时用 `slog.Default()` |
| `(*Hub).Subscribe()` | 订阅，返回只读通道、取消函数和错误（满了返回 `core.conflict`） |
| `(*Hub).Publish(事件)` | 发给所有订阅者；类型不对返回 `core.invalid_argument`；时间为空时自动填 UTC |
| `(*Hub).Progress(任务编号, 模块, 消息)` | 推送任务进度 |
| `(*Hub).Done(任务编号, 模块, 错误)` | 推送任务完成；错误为 nil 表示成功，失败时只带 `errs.ToPublic` 的三项，绝不带 Detail |
| `(*Hub).GuardPending(类型, 剩余秒数)` | 推送 `guard.pending`：`module` 填危险改动类型，`seconds` 填剩余秒数；**不带确认令牌** |
| `(*Hub).GuardReverted(类型, 原因)` | 推送 `guard.reverted`：`module` 填类型，`reason` 填恢复原因（打码后） |
| `(*Hub).Alert(消息)` | 推送 `alert`：需要人工处理的提醒，例如自动恢复失败 |
| `AuditEntry` | 一条审计记录 |
| `MaxFieldLen`、`MaxListLimit` | 审计字段长度上限（512 字符）、`List` 每页上限（500） |
| `NewAuditor(数据库, 时钟)` | 创建审计器；时钟为空时用默认时钟 |
| `(*Auditor).Audit(ctx, 操作人, 操作, 对象, 结果, IP, 说明)` | 写一条审计记录；操作人、操作、结果不能为空，操作建议写成 `模块名.动作` |
| `(*Auditor).List(ctx, 条数, 在此编号之前)` | 从新到旧翻页读取审计记录，给以后的“登录记录”页面用 |
| `HookCertRenewed` 等 4 个常量 | `cert.renewed`、`site.before_delete`、`app.before_uninstall`、`app.after_uninstall` |
| `HookTimeout` | 每个处理函数的时间上限（30 秒） |
| `HookFunc` | 处理函数类型 |
| `NewHooks(日志器)` | 创建钩子登记表 |
| `(*Hooks).On(名字, 模块, 处理函数)` | 登记处理函数 |
| `(*Hooks).Emit(ctx, 名字, 数据)` | 按登记顺序调用 |

## 钩子规则

- 按登记顺序依次调用；每个处理函数单独限时 30 秒，panic 会被兜住，当作这个处理函数出错。
- 名字带 `before_` 的（`site.before_delete`、`app.before_uninstall`）：任一处理函数出错就停下，后面的不再调用，
  返回 `events.hook_rejected`，说明里写明是哪个模块、为什么不同意，并用 `Err` 保留原来的统一错误（`errs.Is` 能查到）。
- `cert.renewed`、`app.after_uninstall`：全部调用，出错只写日志（打码），`Emit` 返回 nil。
- 每个处理函数拿到 `data` 的独立副本，改了也不影响别的模块。
- **`data` 只放编号、域名、软件名这类普通信息，禁止放秘密**（密码、令牌、私钥一律不许放）。
- 处理函数要理会 `ctx`：超时后面板不再等它，但不理会 `ctx` 的处理函数会在后台继续跑完。

## 依赖

`core/errs`、`core/secret`（打码）、`core/clock`（UTC 时间）、`core/store`（审计表）。不导入 `jobs`、`guard`（它们以后会导入本包）。

## 设置项

没有。
