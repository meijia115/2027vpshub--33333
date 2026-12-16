# 开工包：F1 第 4 次 —— core 基础工具（下之二：jobs、guard）

- 派发日期：2026-12-16
- 派发人：总指挥
- 接收人：地基开发子智能体（jobs 一个、guard 一个，目录互不重叠）；另派一个**只读挑错子智能体**复查 guard
- 本次分支：`dev/core`（与 `main` 同步，均为 `b513a89`，含 core-01～core-03 全部内容）
- 交付单：`docs/deliveries/core-04.md`（由总指挥汇总）
- 状态：✅ 项目主人已确认（2026-12-16），已派发

> 做完后 `internal/core/` 12 个包全部完成。原计划的“清单 + 下载”顺延为 core-05，做完 F1 收尾。

---

## 固定开头

你是 VPS Hub 新项目的开发智能体，负责**第一段地基**的第 4 步里你被分配的那个包。
1. 先完整阅读下面“必读文件”，再开始写代码。
2. 宪法和接口约定不能改；遇到冲突或不清楚的地方，停下来写进交付说明的“有疑问的地方”，不要自己猜。
3. 只能改“可以改的文件”白名单里属于你的部分。
4. 不得出现任何具体已有服务器的信息；测试里只用假数据。
5. 完成后把交付说明交给总指挥，由总指挥汇总成 `docs/deliveries/core-04.md`。

---

## 一、本次任务范围

| 需求编号 | 包 | 内容 |
|---|---|---|
| F1-09 | `internal/core/jobs` | 后台任务和定时任务；同名不并发；按面板时区；可声明所需内存，不够就推迟 10 分钟；任务状态写 `core_tasks`；面板重启时把“进行中”的任务标为“已中断” |
| F1-07 | `internal/core/guard` | 改前快照 → 应用 → 自检 → 等待确认（默认 30 秒，面板迁 443 为 60 秒，一次性确认令牌）；自检失败或超时自动恢复；确认后才执行持久化回调；状态存 `core_guard`，面板重启后继续倒计时或立即恢复；同一类型同一时间只允许一个未确认改动 |
| T-02（地基部分） | `guard` | 30 秒不确认自动恢复；面板中途重启后照样恢复；恢复后内容和改动前一致（用假的“防火墙”演示，真正的防火墙规则测试由 F2 补） |
| 配套 | `internal/core/events` | 新增 3 个便捷函数（见第三节第 4 条），只新增不改旧的 |
| 配套 | `internal/core/errs` | 新增本次要用的错误编号（总指挥派发前直接加好） |

## 二、必读文件

1. `00-宪法.md`（重点第 5、11、12、23、30 条）
2. `01-架构与目录.md`（第二、四、五节）
3. `02-接口约定.md`（第一、三·4、四、五、七、十节）
4. `03-编码规范.md`（全文）
5. `04-模块需求/F1-地基core与下载.md`；浏览 `F2-防火墙.md`（F2-06～F2-08、F2-11）、`F4-443主链路.md`（F4-08、F4-11、F4-13）、`F5-网页接口网页框架命令行.md`（F5-03、F5-10）——了解 guard、jobs 将来怎么被调用
6. `05-验收标准.md`（T-02）
7. `交接说明.md`、`acceptance/core-03.md`、`deliveries/core-03.md`
8. `internal/core/` 下已完成 10 个包的 `README.md`（重点 `store`、`clock`、`secret`、`events`、`host`）

## 三、总指挥已定下的做法

### 1. 包之间的关系（不许循环）

| 包 | 允许导入的项目包 |
|---|---|
| `jobs` | `clock`、`errs`、`events`、`host`、`secret`（只用随机编号）、`store` |
| `guard` | `clock`、`errs`、`events`、`secret`（随机令牌）、`store` |

- `jobs` 和 `guard` **互不导入**。guard 的倒计时用自己的计时器，不借用 jobs。
- 时间一律用 `clock`：存 UTC，定时按面板时区；计时器和“现在”必须能在测试里替换（例如字段 `now func() time.Time`、`afterFunc func(d, f) stopper`），**测试里不许真的等 30 秒**。
- 日志用 `log/slog`，可选注入，为空用 `slog.Default()`；写日志的文字先经 `secret.Redact`。
- 不新增数据库表，**也不新增 002 升级脚本**：`core_tasks`、`core_guard` 的字段已够用。

### 2. jobs（F1-09）

形状建议（可以补充，不能缺）：

```go
type Job struct {
    Name      string                                              // 任务名，格式 模块名.动作，例如 sites.cert_renew；同名不并发
    Module    string                                              // 发起模块
    MinFreeMB uint64                                              // 需要的空闲内存（MB），0 表示不检查
    Run       func(ctx context.Context, p Progress) (any, error)  // 返回值会转成 JSON 存进 core_tasks.result
}
type Progress func(message string)                                // 推送中文进度（经 events.Hub.Progress）

type Registry interface {                                        // 02 号第五节 Module.Jobs(j jobs.Registry) 用它
    Daily(job Job, hour, minute int) error                        // 每天 时:分（面板时区）
    Every(job Job, interval time.Duration) error                  // 固定间隔（最短 1 分钟）
}

type Manager struct{ ... }
func New(db *store.DB, c *clock.Clock, hub *events.Hub, mem MemoryFunc, logger *slog.Logger) *Manager
func (m *Manager) MarkInterrupted(ctx) (int, error)               // 启动时调用：pending、running 一律标成 interrupted
func (m *Manager) Submit(ctx, job Job) (taskID string, err error) // 手动任务：立刻返回编号，后台执行
func (m *Manager) Get(ctx, taskID string) (Task, error)           // 给 GET /api/tasks/<id>
func (m *Manager) Start(ctx)                                      // 开始跑定时任务
func (m *Manager) Stop(ctx) error                                 // 停止接新任务，等正在跑的结束（有上限）
```

`MemoryFunc` 是“取可用内存”的函数（`func(ctx) (uint64, error)`，真实环境用 `host.Probe.Memory` 的 `Available`），测试里替换。

规则：

1. **任务编号**：`secret.RandomID()`（32 位十六进制）。每个任务一行 `core_tasks`：创建时 `pending`，开始执行 `running`，结束 `succeeded` / `failed`，时间都存 UTC。失败时 `error_code`、`error_what`、`error_fix` 来自 `errs.ToPublic`（**绝不存 Detail**）；`result` 存 JSON（超过 64KB 不存，记一句说明）。
2. **同名不并发**：内存里记“正在跑的任务名”。手动 `Submit` 时同名在跑 → 返回 `core.conflict`（“这个操作正在进行，请等它完成”），不建任务行；定时任务碰到同名在跑 → 跳过这一次，写一行日志。
3. **内存不够**：执行前取一次可用内存，小于 `MinFreeMB`：
   - 定时任务：推迟 10 分钟再看（推迟期间任务行保持 `pending`，推送一条进度“内存不够，10 分钟后再试”）；推迟后到点仍按正常排期，不会越积越多；
   - 手动任务：最多推迟 3 次（共 30 分钟），仍不够就失败，错误 `jobs.low_memory`。
   - 取内存失败时**不推迟**，照常执行（宁可执行，也不能因为读不到内存让证书续期这类任务永远不跑），写一行日志。
4. **定时**：`Daily` 用 `clock.NextDaily` 算下一次（UTC），面板时区改了以后下一次排期按新时区；`Every` 最短 1 分钟。同一个任务名只能登记一次，重复登记返回 `core.conflict`。`Start` 之前登记的都要排上，`Start` 之后登记的也要能排上。
5. **兜底**：每个任务的 `Run` 在自己的协程里执行，panic 被捕获，当作 `core.internal` 失败，面板不崩溃（03 号第三节第 6 条）。任务完成时调用 `events.Hub.Done`。
6. **重启**：`MarkInterrupted` 把 `pending`、`running` 改成 `interrupted` 并补上 `finished_at`、错误编号 `jobs.interrupted`，返回改了几条。
7. **单写连接**：所有写库用 `db.Exec`（不要在 `db.Tx` 回调里再调 `db.Exec`）。
8. **清理旧记录**（防止 1GB 小机器上表越来越大）：`Start` 时自动登记一个内部定时任务 `core.tasks_cleanup`，每天 04:30（面板时区）删除 30 天前已结束的任务，且只保留最新 5000 条已结束任务。
9. 测试：真 SQLite（`store.Open(ctx, config.ForRoot(t.TempDir()))`）；可替换的“现在”和计时器；必须通过 `go test -race`。至少覆盖：成功、失败、panic、同名冲突（手动报错 / 定时跳过）、内存不足推迟（定时 10 分钟、手动 3 次后失败、取内存失败不推迟）、`Daily` 跨时区和跨天、`MarkInterrupted`、`Get` 查不到返回 `core.not_found`、结果超长、清理任务、`Stop` 后不再接任务。

### 3. guard（F1-07、T-02 地基部分）——最关键

形状建议：

```go
type Kind struct {                                         // 每种危险改动登记一次（例如 "firewall"、"edge"、"panel_443"）
    Name    string
    Restore func(ctx context.Context, snapshot string) error // 按改前快照恢复原样；面板重启后也靠它恢复
}
type Spec struct {
    Kind      string
    Timeout   time.Duration                    // 0 = 30 秒；只允许 30～60 秒
    Snapshot  string                           // 改前快照（可能含秘密，加密存库）
    Apply     func(ctx context.Context) error  // 真正去改
    SelfCheck func(ctx context.Context) error  // 改后自己检查能不能连通；nil 表示不检查
    Persist   func(ctx context.Context) error  // 确认保留后才执行的持久化落盘；nil 表示不需要
}
type Guard struct{ ... }
func New(db *store.DB, c *clock.Clock, hub *events.Hub, logger *slog.Logger) *Guard
func (g *Guard) RegisterKind(k Kind) error
func (g *Guard) Resume(ctx) error                          // 启动时调用（02 号第五节：开库后、各模块登记前）
func (g *Guard) Begin(ctx, spec Spec) (Pending, error)     // 返回一次性确认令牌和截止时间
func (g *Guard) Confirm(ctx, token string) error           // 确认保留
func (g *Guard) RevertNow(ctx, token string) error         // 我点“立即恢复”
func (g *Guard) Active(ctx, kind string) (*Pending, bool)  // 某类型有没有正在等确认的改动（给防火墙“恢复期间锁住其他操作”用，不含令牌）
```

**Begin 的固定顺序（顺序不能变，这是“改到一半断电也能恢复”的关键）：**

1. 检查：类型已登记、`Apply` 不为空、超时在 30～60 秒、这个类型没有正在等确认的改动（有就返回 `guard.busy`）。
2. **先存档，再动手**：生成令牌，快照用 `db.Encrypt` 加密，写一行 `core_guard`（`status=pending`，**截止时间先写成“现在”**）。这样万一应用到一半面板崩了，重启后会立刻恢复。
3. 执行 `Apply`。失败 → 调 `Restore` 恢复 → 记 `reverted`，返回 `guard.apply_failed`。
4. 执行 `SelfCheck`。失败 → 调 `Restore` → 记 `reverted`，推送 `guard.reverted`，返回 `guard.selfcheck_failed`。
5. 自检通过 → 把截止时间改成“现在 + 超时”，启动倒计时，推送 `guard.pending`（带剩余秒数），返回令牌和截止时间。
6. 倒计时到点 → `Restore` → 记 `reverted`（原因“30 秒内没有确认，已自动恢复”）→ 推送 `guard.reverted`。

**令牌：**

- 令牌 = `secret.RandomHex(32)`（64 位十六进制），只在 `Begin` 的返回值里给一次。
- `core_guard.token` 这一栏不是加密栏（001 已冻结），所以**只存令牌的 SHA-256 指纹**，绝不存令牌原文；令牌原文登记到打码表（`secret.RegisterRedact`），任何日志、事件里都不能出现。
- 一次性：`Confirm` 用指纹查找，只有 `status=pending` 且没过截止时间才算数，成功后状态改为 `confirmed`，同一个令牌再用一次返回 `guard.token_invalid`。查不到、过期、已用过统一返回 `guard.token_invalid`（不告诉对方是哪一种）。比较用常量时间。
- “跨域名”：令牌本身就是凭证，不和登录会话或域名绑定；面板迁 443 时网页从新域名打开确认链接即可（链接和免登录确认由 F4/F5 负责，guard 只负责“认令牌”）。

**确认与持久化：**

- `Confirm` 成功：先停倒计时、改为 `confirmed`，**再**执行 `Persist`（F2-08：持久化只在确认后写）。
- `Persist` 失败：改动保持生效（你已经确认能连上），状态仍是 `confirmed`、`reason` 写原因，返回 `guard.persist_failed`（What：“设置已保留，但没能保存到硬盘，服务器重启后会回到原来的设置”）。这是安全方向的失败，不会失联。
- 确认和倒计时到点同时发生时，只能有一个成功：用数据库条件更新（`UPDATE … WHERE status='pending'`，看影响行数）判定谁先到。

**恢复失败：**

- `Restore` 出错（包括 panic、超过 60 秒）：状态记 `failed`、`reason` 写原因，推送一条 `alert`：“自动恢复失败，请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset”。返回 `guard.restore_failed`。
- 恢复不跟随调用方的取消（`context.WithoutCancel` + 60 秒上限），保证一定尝试恢复。

**面板重启（`Resume`）：**

- 读出全部 `pending`：截止时间已过 → 立刻恢复；没过 → 按剩余时间继续倒计时（令牌仍有效，网页还能确认）。**项目主人已拍板（2026-12-16）：接着倒计时。**
- 类型没登记（找不到 `Restore`）：记 `failed`、推送 `alert`，不阻止面板启动。
- 恢复只调用一次，不能因为 `Resume` 被调两次而恢复两次。

**其他：**

- 一个类型同一时间只一个 `pending`：内存检查 + 001 里已有的部分唯一索引双保险。
- 快照、令牌都可能含秘密：错误详情、日志、事件里都不能出现。
- 测试（必须通过 `-race`，不许真等 30 秒）至少覆盖：成功确认并持久化；超时自动恢复（**T-02**：恢复后“假防火墙”内容和改动前逐字一致）；自检失败恢复；应用失败恢复；恢复失败记 `failed` 并发 `alert`；`Persist` 失败；令牌用两次、过期、乱填；同类型第二个 `Begin` 返回 `guard.busy`、不同类型互不影响；确认与到点同时发生只有一个生效；**模拟重启**（新建一个 `Guard` 接同一个数据库）：已过期的立刻恢复、未过期的继续倒计时后恢复、未登记类型记 `failed`；“应用到一半崩溃”（存档后不调用后续步骤，直接模拟重启）→ 立刻恢复；数据库里找不到令牌原文、快照是密文；`RevertNow`；`Active`。

### 4. events（配套，只新增）

在 `hub.go` 新增 3 个便捷函数（测试和 README 一并补）：

- `GuardPending(kind string, seconds int)`：推送 `guard.pending`，`Module` 填类型、`Seconds` 填剩余秒数，**不带令牌**。
- `GuardReverted(kind, reason string)`：推送 `guard.reverted`。
- `Alert(message string)`：推送 `alert`。

由 guard 子智能体负责这一处。

### 5. errs（配套，总指挥已加好，常量名 `JobsLowMemory`、`JobsInterrupted`、`GuardBusy`、`GuardApplyFailed`、`GuardSelfcheckFailed`、`GuardTokenInvalid`、`GuardPersistFailed`、`GuardRestoreFailed`、`GuardUnknownKind`）

| 编号 | 出了什么事 | 你该怎么做 |
|---|---|---|
| `jobs.low_memory` | 服务器空闲内存不够，任务推迟 30 分钟后仍无法执行 | 关掉暂时不用的软件后再试 |
| `jobs.interrupted` | 面板重启，这个任务被中断了 | 需要的话请重新操作 |
| `guard.busy` | 上一个危险改动还在等你确认，请先确认或恢复它 | 在页面顶部的倒计时条上点“确认保留”或“立即恢复” |
| `guard.apply_failed` | 改动没能生效，已恢复原来的设置 | 查看任务日志里的原因 |
| `guard.selfcheck_failed` | 改动后自检不通过，已自动恢复原来的设置 | 查看任务日志里的检查结果 |
| `guard.token_invalid` | 确认链接已失效（已用过、已过期或不正确） | 如果设置已经恢复，请重新操作一次 |
| `guard.persist_failed` | 设置已保留，但没能保存到硬盘，服务器重启后会回到原来的设置 | 请把日志发给我 |
| `guard.restore_failed` | 自动恢复失败，需要手动处理 | 请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset |
| `guard.unknown_kind` | 使用了没有登记的危险改动类型 | 请把日志发给我 |

### 6. 通用要求（同 core-03）

- 每个包中文 `README.md`；`doc.go` 去掉“目前只是空包”。
- 覆盖率每包 ≥ 85%（门槛 80%）；每个对外函数一个正常、一个出错测试；测试不联网、不要 root、不执行真实系统命令、Windows 上也能跑通。
- 假秘密用 `FAKE_SECRET_` 前缀；测试清理用 `t.Cleanup`；不要 `defer` 调用带返回值的函数。
- 中文注释写“为什么”；LF 换行、制表符缩进、无行尾空格、无 BOM。
- **每次写文件不超过约 200 行**，大的拆成多个文件（上次一次写太多导致中途停止）。
- 不新增第三方依赖，`go.mod`、`go.sum` 不变。

## 四、可以改的文件（白名单）

```
jobs 子智能体：  internal/core/jobs/**
guard 子智能体： internal/core/guard/**
                 internal/core/events/hub.go、hub_test.go、README.md（只新增第三节第 4 条的 3 个函数）
总指挥：         internal/core/errs/codes.go、README.md（只新增编号）
                 docs/deliveries/core-04.md、本开工包
```

其余一律只读。

## 五、已经可以用的地基功能

`config`、`errs`、`clock`（`Now`、`NextDaily`、`FormatUTC`、`ParseUTC`）、`secret`（`RandomID`、`RandomHex`、`RegisterRedact`、`Redact`）、`execx`、`safefile`、`store`（`Exec`、`Query`、`QueryRow`、`Tx`、`Encrypt`、`Decrypt`）、`host`（`Probe.Memory` 的 `Available`）、`svc`、`events`（`Hub.Progress`、`Hub.Done`、`Hub.Publish`、`Auditor`、`Hooks`）。

## 六、交付要求

每个子智能体交一份交付说明给总指挥（对外函数清单、文件清单、故意违规自测方法、建议的一次提交、疑问、最没把握的地方）。guard 另由只读挑错子智能体按“会不会失联、会不会丢数据、会不会泄露令牌或快照”逐条复查，挑错报告附在交付单里。本次没有可装上 VPS 的功能，第三关仍用“本机验证 + GitHub 验证”代替。
