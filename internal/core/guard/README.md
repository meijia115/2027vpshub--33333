# guard：危险改动的“改前快照 → 应用 → 自检 → 等确认 → 自动恢复”

## 做什么

需求 F1-07、T-02（地基部分），宪法第 12 条“永远不失联”：防火墙、Xray/边缘、面板迁 443 这类一改错就可能连不上服务器的改动，
一律先存档、再动手；改完自检；自检通过后等你在 30 秒内（面板迁 443 为 60 秒）点“确认保留”，没确认就自动恢复原来的设置。
面板重启后接着倒计时：没过截止时间的按剩余时间继续，过了的立刻恢复（项目主人 2026-12-16 拍板）。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Kind` | 一种危险改动：名字、`Restore`（按快照恢复原样）、`Persist`（可选，把当前正在生效的设置保存到硬盘）。面板重启后两者都要能用，所以只能依赖快照和系统当前状态 |
| `Spec` | 一次危险改动：类型、等待时间（0 = 30 秒，只允许 30～60 秒）、改前快照（不能为空）、`Apply`、`SelfCheck`、`Persist` |
| `Pending` | 正在等确认的改动：类型、令牌（只在 `Begin` 返回时有）、截止时间。`String()`、`LogValue()` 把令牌显示为 `******` |
| `DefaultTimeout`、`MinTimeout`、`MaxTimeout` | 30 秒、30 秒、60 秒；重启后接着倒计时也最多再等 `MaxTimeout` |
| `ApplyLimit`、`SelfCheckLimit`、`RestoreLimit`、`PersistLimit` | 回调时间上限：60 秒、30 秒、60 秒、60 秒 |
| `TokenBytes` | 令牌随机字节数（32，即 64 位十六进制） |
| `StatusPending` 等 4 个常量 | `core_guard.status` 只有 `pending`、`confirmed`、`reverted`、`failed` |
| `AlertMessage` 等 4 条提醒 | 自动恢复失败；启动时没能读出上次未完成的改动；确认后没能保存到硬盘；已恢复但多次没能记进数据库 |
| `New(数据库, 时钟, 推送中心, 日志器)` | 创建；时钟为空用系统时间，推送中心为空建一个空的，日志器为空用 `slog.Default()` |
| `(*Guard).Resume(ctx)` | 启动时调用，读出重启前留下的行：已登记的类型马上处理，没登记的先挂起。只有读库失败才返回错误 |
| `(*Guard).RegisterKind(类型)` | 登记一种危险改动，并立刻处理这个类型挂起的行；名字不对或没有恢复函数返回 `core.invalid_argument`，重复返回 `core.conflict` |
| `(*Guard).Seal(ctx)` | 启动流程最后调用：仍没登记的类型的挂起行记 `failed`、推送 `alert` |
| `(*Guard).Begin(ctx, 改动)` | 执行一次危险改动，返回一次性令牌和截止时间 |
| `(*Guard).Confirm(ctx, 令牌)` | 确认保留，成功后才保存到硬盘 |
| `(*Guard).RevertNow(ctx, 令牌)` | 网页上的“立即恢复” |
| `(*Guard).Active(ctx, 类型)` | 这个类型有没有正在进行的改动（应用中、等确认、保存中、恢复中、重启后挂起都算），不含令牌 |

## 启动顺序（固定）

开库 → `Resume` → 各模块 `RegisterKind` → `Seal` → 对外服务。

- `Resume` 只把重启前留下的 `pending` 行和“已确认、待落盘”的行读进内存，按类型挂起，**不因类型还没登记就判失败**。
  挂起期间这个类型的 `Begin` 返回 `guard.busy`，`Active` 返回 true（不含令牌）。
- `RegisterKind` 登记时立刻处理这个类型挂起的行：截止时间已过 → 立刻恢复（`RegisterKind` 等恢复做完才返回，最多 60 秒）；
  没过 → 按剩余时间（最多 60 秒，防系统时间往回跳）继续倒计时，令牌仍有效；快照解不开 → 记 `failed`、推送 `alert`；
  “待落盘” → 补调 `Kind.Persist`。这些失败只记日志、推送 `alert`，`RegisterKind` 照样返回 nil，不阻止启动。
- `Seal`：到这时仍没登记的类型，挂起的 `pending` 行记 `failed`（原因“没有登记这个危险改动类型”）、推送 `alert`，返回 `guard.restore_failed`；
  “待落盘”的行写原因、推送 `alert`。`Seal` 之后再登记的类型照常可用，只是不会再有挂起行。可以重复调用。
- 先 `RegisterKind` 再 `Resume` 也一样正确：已登记的类型在 `Resume` 里马上处理。
- 同一行在本进程里只处理一次：`Resume` 被调几次、是否交错都一样；已确认的行绝不会被重新倒计时。
- `Resume` 读库失败：先推送 `alert`（“没能检查上次未完成的危险改动，请用 SSH 执行 vps firewall-reset 或 vps xray-reset 确认”）再返回错误。
  **调用方只记日志，不要因此退出**；`Seal` 返回的错误同样只记日志。

## Begin 的固定顺序（不能调换）

1. 检查：等待时间 30～60 秒、`Apply` 不为空、快照不为空、这个类型没有正在进行的改动（有就返回 `guard.busy`）、类型已登记、
   `Spec.Persist` 不为空时 `Kind.Persist` 也不能为空（否则 `core.invalid_argument`，Detail 写类型）。
2. 先存档再动手：令牌 = `secret.RandomHex(32)`，原文登记打码；快照用 `db.Encrypt` 加密；写一行 `pending`，**截止时间先写成“现在”**。
3. 执行 `Apply`（最多 60 秒）；失败、panic、超时 → 恢复 → 记 `reverted`、推送 `guard.reverted` → 返回 `guard.apply_failed`。
4. 执行 `SelfCheck`（最多 30 秒）；失败、panic、超时 → 恢复 → 记 `reverted`、推送 `guard.reverted` → 返回 `guard.selfcheck_failed`。
   第 3、4 步**超时**时回调可能还在后台跑：先恢复一次并返回上面的错误（这次恢复失败则返回 `guard.restore_failed` 并推送 `alert`），
   但不记最终状态、不放开类型（`Begin` 返回 `guard.busy`，`Active` 返回 true）；等回调真正结束后**再恢复一次**，
   以这次结果记 `reverted` 或 `failed`（失败推送 `alert`；这次恢复超时则等它退出才放开），然后才放开类型。
   普通失败（返回错误、panic）时回调已经结束，恢复一次即放开。
5. 截止时间改成“现在 + 等待时间”（截到整秒），启动倒计时，推送 `guard.pending`（带剩余秒数、不带令牌）。
6. 倒计时到点 → 恢复 → 记 `reverted`（原因“30 秒内没有确认，已自动恢复”）→ 推送 `guard.reverted`。

## 规则

- **令牌**：库里 `core_guard.token` 只存 SHA-256 十六进制指纹，原文只在 `Begin` 的返回值里出现一次；日志、事件里都没有。
  查不到、过期、已用过一律返回 `guard.token_invalid`；指纹比较用常量时间。令牌不和登录会话、域名绑定（跨域名确认由 F4/F5 负责）。
- **谁先到**：确认、立即恢复、倒计时到点先在内存里抢（锁内改阶段），再用数据库条件更新 `WHERE status='pending'` 看影响行数做第二道保险。
  确认没写进库时不算确认，放回倒计时，到点照样恢复。
- **确认与保存到硬盘**：先停倒计时，用**同一条** UPDATE 改为 `confirmed` 并把 `reason` 写成“待落盘”，再保存：`Spec.Persist` 优先，
  否则 `Kind.Persist`；重启后才确认的改动只能用 `Kind.Persist`。保存成功清空 `reason`；失败（含 panic、超过 60 秒）返回 `guard.persist_failed`，
  改动保持生效、状态仍是 `confirmed`、`reason` 写固定原因——这是安全方向的失败。两边都没有 `Persist` 的类型确认时直接清空 `reason`。
  确认后、保存前面板崩了：重启后 `Resume` 找到“待落盘”的行，等类型登记时补调 `Kind.Persist`（失败推送 `alert`，不阻止启动）。
  保存做完才放开这个类型：`Kind.Persist` 保存的是“当前状态”，提前放开会把还没确认的新改动存进硬盘。
- **确认、保存、恢复都不跟随调用方的取消**（`context.WithoutCancel` + 时间上限）：网页断开也要记下、存好、恢复掉。
- **恢复**：最多等 60 秒，panic 被兜住。恢复失败（出错、panic、超时、类型没登记、快照解不开）→ 记 `failed`、`reason` 写固定原因 →
  推送 `alert`（“请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset”）→ 返回 `guard.restore_failed`。
  恢复超时后，直到恢复函数真正退出，这个类型一直占着（`Begin` 返回 `guard.busy`），防止旧快照晚到覆盖新改动。
- **恢复成功但没能记进库**：后台按 1、2、4、8、16 秒重试写 `reverted`，5 次都失败推送 `alert`。库里仍是 `pending`，重启后会再恢复一次。
- **数据库状态最后改**：恢复到一半面板崩了，记录仍是 `pending`，重启后再恢复一次，所以 `Restore` 必须能重复执行。
- **同类型只一个**：内存检查（从第 1 步起就占住）+ 001 的部分唯一索引 `core_guard_one_pending` 双保险；不同类型互不影响。
- **秘密**：快照只以密文落库；`reason` 和事件只用固定文字。回调（`Apply`、`SelfCheck`、`Restore`、`Persist`）返回的错误
  **不包装进**返回给调用方的统一错误（Detail 只写 `kind=…；step=…`），原始错误只经 `secret.Redact` 写进日志。

## 给调用方的要求

- `Restore` 只能依赖快照，`Kind.Persist` 只能依赖系统当前状态（面板重启后没有 `Begin` 时的闭包）；两者都要能重复执行。
- **回调时限**：`Apply` 60 秒、`SelfCheck` 30 秒、`Restore` 60 秒、`Persist` 60 秒。超时后 guard 不再等它、按失败处理，
  但回调可能仍在后台跑完——所以 `Restore` 必须能覆盖 `Apply` 的结果，且可重复执行。回调要理会 `ctx`（超时或调用方取消时 `ctx` 会被取消）。
  `Apply`/`SelfCheck` 超时后，guard 会等回调真正结束再恢复一次，所以 `Restore` 必须可重复执行。
- **回调错误规则**：各模块回调返回的错误不得包含配置原文或秘密（guard 虽然不外泄它们，但日志打码只认已登记的秘密）。
- **Tx 限制**：guard 的任何方法、以及各回调里，都不能在 store 的 `db.Tx` 回调中调用——写连接只有 1 个，会一直卡住。
- 需要落盘的类型请提供 `Kind.Persist`；只给 `Spec.Persist` 不给 `Kind.Persist` 的 `Begin` 会被拒绝。

## 依赖

`core/clock`、`core/errs`、`core/events`、`core/secret`、`core/store`（测试另用 `core/config`）。不导入 `jobs`。

## 设置项

没有。
