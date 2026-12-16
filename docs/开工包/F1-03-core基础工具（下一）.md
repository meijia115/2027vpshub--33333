# 开工包：F1 第 3 次 —— core 基础工具（下之一：host、svc、events）

- 派发日期：2026-12-16
- 派发人：总指挥
- 接收人：地基开发智能体（第一段，#1）
- 本次分支：`dev/core`（与 `main` 同步，均为 `ca9c0cd`，含 core-01、core-02 全部内容）
- 交付单：`docs/deliveries/core-03.md`
- 状态：✅ 项目主人已确认（2026-12-16），已派发

> 项目主人已拍板（2026-12-16）：core 剩下的 5 个包**分两次交付**——本次（core-03）做 `host`、`svc`、`events`；下一次（core-04）做 `jobs`、`guard`。原计划的“清单 + 下载”顺延为 core-05。
> 公网 IP **只看本机网卡 + GCP 机器内部信息服务，不访问任何外部网站**；都查不到时提示在系统设置里手动填写（I-13）。

---

## 固定开头

你是 VPS Hub 新项目的开发智能体，负责**第一段地基**的第 3 步。
1. 先完整阅读下面“必读文件”，再开始写代码。
2. 宪法和接口约定不能改；遇到冲突或不清楚的地方，停下来写进交付单的“有疑问的地方”，不要自己猜。
3. 只能改“可以改的文件”白名单里的内容。
4. 不得出现任何具体已有服务器的信息；测试里只用假数据（IP 只用文档保留地址 `192.0.2.x`、`198.51.100.x`、`203.0.113.x`、`2001:db8::/32`）。
5. 完成后提交交付单：`docs/deliveries/core-03.md`。

---

## 一、本次任务范围

| 需求编号 | 包 / 文件 | 内容 |
|---|---|---|
| F1-13 | `internal/core/host` | 系统名称和版本、CPU 架构、内存和虚拟内存、硬盘剩余、云厂商识别（至少 GCP）、公网 IPv4/IPv6、当前 SSH 端口、时间是否已同步 |
| F1-08 | `internal/core/svc` | 启动、停止、重启、重载、开机自启开关、状态、最近 N 行日志；写服务文件统一加“失败自动重启、不限制重启次数”；实现 `safefile.Reloader` |
| F1-12 | `internal/core/events` | 任务进度推送（02 号第十节）、审计日志写 `core_audit`（含真实 IP、秘密打码）、进程内事件钩子（4 个标准钩子） |
| T-08 | `events` | 补齐本批范围：进度推送、审计、钩子出错日志里都看不到假秘密 |
| 配套 | `internal/core/config` | 新增本次要用的路径和程序登记（见第三节第 2 条） |
| 配套 | `internal/core/errs` | 新增本次要用的错误编号（见第三节第 6 条） |
| 配套 | 根目录 `README.md` | “当前进度”和“第三方依赖”两段已过时，按实际情况更新 |

`jobs`、`guard` 留到 core-04，本次**不动**它们的 doc.go。

## 二、必读文件（都在仓库 `docs/` 下）

1. `00-宪法.md`（v1.1，重点第 11、12、23、24、25、26、27 条）
2. `01-架构与目录.md`（v1.2，重点第二、三、四、五节）
3. `02-接口约定.md`（v1.1，重点第一、二、四、七、十节）
4. `03-编码规范.md`（v1.2，**全文**）
5. `04-模块需求/00-索引.md`、`04-模块需求/F1-地基core与下载.md`；另外浏览 `F2-防火墙.md`（F2-03 要用 SSH 端口）、`F5-网页接口网页框架命令行.md`（F5-03 要用事件推送）
6. `05-验收标准.md`（第一、二、三节）
7. `06-协作规则.md`
8. `交接说明.md`、`deliveries/core-02.md`、`acceptance/core-02.md`（已定案的约定和踩过的坑）
9. `internal/core/` 下 7 个已完成包的 `README.md`

## 三、总指挥已定下的做法（以这里为准，文档没写的细节照这里做）

### 1. 包之间的关系（不许循环）

| 包 | 允许导入的项目包 |
|---|---|
| `host` | `config`、`errs`、`execx`（只用 `Runner` 接口） |
| `svc` | `config`、`errs`、`execx`（`Runner`）、`safefile` |
| `events` | `errs`、`secret`（打码）、`clock`、`store` |

- 下一次的 `jobs` 会导入 `events`、`store`、`host`、`clock`；`guard` 会导入 `events`、`store`、`secret`。所以本次三个包**都不能导入 jobs、guard**，`store` 也不能反过来导入 `events`。
- 不新建 01 号目录树以外的包（depcheck 会拦）。
- 日志统一用标准库 `log/slog`：需要写日志的类型接受一个可选的 `*slog.Logger`，为空时用 `slog.Default()`；写进日志的文字一律先经过 `secret.Redact`（统一错误的 `Error()` 已自带打码）。

### 2. config（配套）

- `Paths` 新增下列字段，`Default()` 和 `ForRoot()` 都要有（测试用 `ForRoot` 在临时目录里放假文件）：

| 字段 | 真实路径 | 用途 |
|---|---|---|
| `OSRelease` | `/etc/os-release` | host：系统名称和版本 |
| `MemInfo` | `/proc/meminfo` | host：内存、虚拟内存 |
| `DMIDir` | `/sys/class/dmi/id` | host：云厂商识别 |
| `SSHDConfig` | `/etc/ssh/sshd_config` | host：SSH 端口（仅在 `sshd -T` 取不到时作为兜底读取，含 `Include` 的文件） |
| `SystemdUnitDir` | `/etc/systemd/system` | svc：写服务文件 |

- 程序登记表新增：`sshd` → `/usr/sbin/sshd`、`ss` → `/usr/bin/ss`、`timedatectl` → `/usr/bin/timedatectl`（Debian 12 / Ubuntu 24 的 `/bin` 已合并到 `/usr/bin`）。README 里的登记表同步更新。
- 原有字段、函数一个都不能改名或删除。

### 3. host（F1-13）

形状建议（可以补充，不能缺）：

```go
type Probe struct { /* Paths、Runner、取网卡地址的函数、GCP 信息服务的地址和 HTTP 客户端（测试可替换） */ }
func New(p config.Paths, r execx.Runner) *Probe
func (p *Probe) OS(ctx) (OSInfo, error)            // ID、VersionID、PrettyName、Supported
func Arch() string                                  // runtime.GOARCH：amd64 / arm64
func (p *Probe) Memory(ctx) (MemInfo, error)       // 总内存、可用内存（MemAvailable）、虚拟内存总量、虚拟内存剩余，单位字节
func DiskFree(path string) (DiskInfo, error)        // 总量、普通用户可用（Bavail），单位字节
func (p *Probe) Cloud(ctx) string                   // "gcp" 或 "other"
func (p *Probe) PublicIPs(ctx) (PublicIPs, error)   // IPv4 列表、IPv6 列表、来源（"interface" / "gcp_metadata"）、是否找到
func (p *Probe) SSHPorts(ctx) (SSHPorts, error)     // 端口列表（排序去重）、每个端口的来源、是否用了兜底 22
func (p *Probe) TimeSync(ctx) (TimeSync, error)     // 是否已同步、是否开了自动对时、是否查得到
func (p *Probe) Snapshot(ctx) Info                  // 上面全部汇总；某一项失败只在该项记下统一错误，整体不失败（给 vps status、概览页用）
```

逐项规则：

1. **系统**：解析 `os-release` 的 `ID`、`VERSION_ID`、`PRETTY_NAME`（注意引号）。`Supported`：`debian` 且版本 ≥ 12，或 `ubuntu` 且版本 ≥ 24.04；其他一律 false（宪法第 2 条）。版本按数字比较，不按字符串比较。
2. **内存**：解析 `meminfo` 的 `MemTotal`、`MemAvailable`、`SwapTotal`、`SwapFree`（单位 kB，换算成字节）。缺 `MemAvailable` 视为读取失败，不要拿 `MemFree` 冒充（下一次 jobs 要靠它判断“内存够不够”）。
3. **硬盘**：Linux / macOS 用 `syscall.Statfs`，放在带 `//go:build linux || darwin` 的文件里；其他系统放 `//go:build !linux && !darwin` 的文件，返回 `host.unsupported`。注意 `Bsize`、`Bavail` 在不同系统、不同 CPU 上类型不同，统一转成 `uint64` 再相乘。**不新增任何第三方依赖**（不要直接用 `golang.org/x/sys`）。
4. **云厂商**：只读本机 `DMIDir` 下的 `product_name`、`sys_vendor`（去掉首尾空白）：`product_name` 是 `Google Compute Engine` 或 `sys_vendor` 是 `Google` → `"gcp"`；读不到或不匹配 → `"other"`。**不联网判断**。
5. **公网 IP**（项目主人已选“只看本机 + GCP 内部信息”）：
   - 先看本机网卡地址：IPv4 只要公网地址（排除 `127/8`、`10/8`、`172.16/12`、`192.168/16`、`100.64/10`、`169.254/16` 和其他非公网段）；IPv6 只要全球单播（排除 `::1`、`fe80::/10`、`fc00::/7` 等）。用 `net/netip` 判断，取网卡地址的函数要能在测试里换掉。
   - 只有在**本机没有公网 IPv4 且 `Cloud()` 是 `gcp`** 时，才问 GCP 内部信息服务：`GET http://169.254.169.254/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip`，请求头 `Metadata-Flavor: Google`。
   - **总指挥决定的例外**：03 号第三节第 5 条要求“外部请求只用 https”。GCP 内部信息服务是本机链路地址、只提供 http、不出公网，不算外部网站，允许用 http，但只许访问这一个固定地址。要求：自建 `http.Client`（超时 2 秒、`Transport.Proxy` 设为 nil、不跟随跳转）；回应头 `Metadata-Flavor` 必须是 `Google`；最多读 64 字节；内容必须是合法的公网 IPv4，否则当作没查到。禁止使用 `http.Get`、`http.DefaultClient`（forbidscan 会拦）。
   - 都没查到：返回“没找到”并带 `host.public_ip_unknown`（What：没能自动查到服务器的公网 IP；Fix：请在系统设置里手动填写公网 IP）。手动填写的值由以后的 settings 模块保存和优先使用，host 不读业务设置项。
6. **SSH 端口（最重要，防火墙 F2-03 靠它“永远放行 SSH”）**：三处来源取**并集**，宁可多、不能少：
   - `sshd -T` 输出里的 `port N` 行（取实际生效的配置，含 Include）；命令失败时退回读 `SSHDConfig` 及其 `Include` 的文件里的 `Port` 行；
   - `systemctl show ssh.socket --property=ActiveState --property=Listen`：**只有 `ActiveState=active` 时**才采用 `Listen` 里的端口（Ubuntu 24 默认用 ssh.socket 监听；Debian 12 上它通常没启用，不能把没启用的配置算进去）；
   - `ss -Htlnp` 里进程名是 `sshd` 的监听端口（地址形如 `0.0.0.0:22`、`[::]:22`、`*:22`）。
   - 端口只接受 1～65535，排序去重，记下每个端口来自哪处。三处都没取到任何端口时，返回 `[22]` 并标记“用了兜底”，**不返回错误**（调用方必须始终拿到至少一个端口）。
   - 注意：execx 对退出码非 0 一律返回 `execx.failed`；这里某一处失败只跳过该处。
7. **时间同步**：`timedatectl show --property=NTPSynchronized --property=NTP`，解析 `NTPSynchronized=yes/no`、`NTP=yes/no`；命令失败时标记“查不到”，不算整体错误。
8. 测试：所有文件读取用 `ForRoot` 临时目录里的假文件；命令用 `execx.Fake`；GCP 信息服务用 `net/http/httptest` 本地假服务器（测试回应头不对、内容不是 IP、内容超长、超时、内网 IP 都当作没查到）；网卡地址用替换函数。**测试 SSH 端口**至少覆盖：只有 sshd -T、只有 ss、ssh.socket 启用与未启用、三处都失败返回 22、非法端口被丢弃、多个端口去重排序。

### 4. svc（F1-08）

形状建议：

```go
type Manager struct { /* Runner、Paths、Applier（safefile）、Logger */ }
func New(r execx.Runner, p config.Paths) *Manager
func (m *Manager) Start / Stop / Restart(ctx, name string) error
func (m *Manager) Reload(ctx, name string) error   // systemctl reload-or-restart；同时满足 safefile.Reloader
func (m *Manager) Enable / Disable(ctx, name string) error   // 只改开机自启，不顺带启停
func (m *Manager) DaemonReload(ctx) error
func (m *Manager) Status(ctx, name string) (Status, error)
func (m *Manager) Logs(ctx, name string, lines int) ([]string, error)
func (m *Manager) WriteUnit(ctx, u UnitSpec) error
func (m *Manager) RemoveUnit(ctx, name string) error   // 停止 → 取消自启 → 删除服务文件 → daemon-reload（给以后卸载软件用）
```

规则：

1. **服务名校验**：只接受 `^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$`，可以带或不带 `.service` 后缀（内部统一补上）；不能以 `-` 开头（防止被当成命令参数），不合格返回 `svc.invalid_name`。
2. **状态**：用 `systemctl show <名称> --no-pager --property=LoadState --property=ActiveState --property=SubState --property=UnitFileState --property=MainPID`（这条命令服务不存在时也返回 0，避免退出码含义不一的问题），**不要用 `systemctl is-active`**（服务没运行时退出码是 3，会被 execx 当成失败）。`Status` 里给出：是否存在、运行状态、子状态、是否开机自启、主进程号，另外给一个中文说明（例如“运行中”“已停止”“启动失败”“没有安装”）。服务没在运行是**一种状态，不是错误**。
3. **日志**：`journalctl --unit=<名称> --lines=<N> --no-pager --output=short-iso --quiet`；N 默认 100，只接受 1～500，超出取边界值。输出已由 execx 打码。
4. **启停失败**：包装成 `svc.action_failed`，What 写明“启动 / 停止 / 重启 / 重载服务 <名称> 失败”，Fix 写“查看该服务的最近日志”；技术细节放 Detail。启动超过 60 秒的情况由 execx 超时兜底，交付单里说明。
5. **写服务文件 `WriteUnit`**：
   - `UnitSpec` 至少包含：名称、中文说明、`ExecStart`（程序绝对路径 + 参数列表）、运行用户和组（可空，空 = root）、工作目录、`EnvironmentFile`（可空）、`After` / `Wants`（可空）、`Type`（默认 `simple`）。**不提供直接写环境变量值的字段**：服务文件是 0644 谁都能读，需要秘密的软件一律用 `EnvironmentFile` 指向 0600 文件（宪法第 23 条）。
   - 由 svc 按固定模板生成内容，**统一写死**：`[Unit]` 里 `StartLimitIntervalSec=0`（不限制重启次数），`[Service]` 里 `Restart=always`、`RestartSec=3`，`[Install]` 里 `WantedBy=multi-user.target`。调用方不能覆盖这三项。
   - 所有字段拒绝换行、回车和其他控制字符（防止注入额外配置行）；`ExecStart` 第一个必须是干净的绝对路径；参数按 systemd 规则加引号转义（`\` 和 `"` 转义，`$` 写成 `$$`，`%` 写成 `%%`），交付单列出转义规则和对照测试。
   - 写入走 `safefile.Apply`：路径 `SystemdUnitDir/<名称>.service`，权限 0644。**不要设 `Check`**：safefile 的临时文件名是 `.<名称>.service.vpshub-tmp-随机`，不以 `.service` 结尾，systemd 的检查工具不认。改为在 `Verify` 里先 `systemctl daemon-reload`，再用 `systemctl show <名称> --property=LoadState` 确认是 `loaded`（不是 `loaded` 就算检查失败，safefile 会自动换回旧文件）。`Apply` 返回失败后，svc 再执行一次 `daemon-reload`（尽力而为，失败写日志），让 systemd 重新读到换回后的文件。
   - 生成内容要有“给定输入 → 生成内容完全一致”的对照测试，标准答案放在 `internal/core/svc/testdata/`（03 号第五节）。
6. 测试全部用 `execx.Fake` 记录参数，核对每个动作发出的命令和参数完全符合预期；写服务文件用 `ForRoot` 临时目录。

### 5. events（F1-12，02 号第七节、第十节）

形状建议：

```go
// 推送（给 /api/events 用）
type Event struct { Type, TaskID, Module, Message string; Time string; OK *bool; Error *errs.Public; Seconds int; Reason string } // JSON 字段名按 02 号第十节：type、task_id、module、message、time，其余字段 omitempty
type Hub struct { ... }
func NewHub(logger *slog.Logger) *Hub
func (h *Hub) Subscribe() (<-chan Event, func())          // 返回通道和取消函数
func (h *Hub) Publish(e Event) error                      // type 只接受 02 号第十节的 5 种
func (h *Hub) Progress(taskID, module, message string)    // task.progress
func (h *Hub) Done(taskID, module string, err error)      // task.done，err 为 nil 表示成功；只带 errs.ToPublic，绝不带 Detail
// 审计
type Auditor struct { ... }
func NewAuditor(db *store.DB, c *clock.Clock) *Auditor
func (a *Auditor) Audit(ctx, actor, action, target, result, ip, detail string) error
func (a *Auditor) List(ctx, limit int, beforeID int64) ([]AuditEntry, error)   // 给以后的“登录记录”页面用
// 钩子
const HookCertRenewed = "cert.renewed"; HookSiteBeforeDelete = "site.before_delete"; HookAppBeforeUninstall = "app.before_uninstall"; HookAppAfterUninstall = "app.after_uninstall"
type Hooks struct { ... }
func NewHooks(logger *slog.Logger) *Hooks
func (h *Hooks) On(name, owner string, fn func(ctx context.Context, data map[string]string) error) error
func (h *Hooks) Emit(ctx, name string, data map[string]string) error
```

规则：

1. **推送**：
   - 时间用 `clock.FormatUTC`（UTC、RFC 3339）；`message`、`reason` 发出前一律 `secret.Redact`。
   - 每个订阅者一个带缓冲的通道（建议 64 条）；**发送不能阻塞**：某个网页卡住、通道满了，就丢掉该订阅者最旧的一条再放新的，绝不拖慢面板其他部分。订阅者上限建议 32 个，超出返回 `core.conflict`。
   - 取消订阅后通道关闭，重复取消不出错；必须通过 `go test -race`。
2. **审计**：
   - 写进 `core_audit`（001 已建好的表，**不改表**）；`at` 用 UTC。
   - 所有文字字段写入前先 `secret.Redact`；每个字段限制长度（建议 512 个字符，超出截断并注明），防止表被撑大。
   - `ip` 用 `net/netip` 解析并规范化（IPv4 映射的 IPv6 转回 IPv4）；允许为空（例如 SSH 里执行的 `vps` 命令没有访客 IP）；格式不对返回 `core.invalid_argument`，不写入。
   - `actor`、`action`、`result` 不能为空，`action` 建议格式 `模块名.动作`。
   - 数据库错误包装成 `store.query_failed`。
3. **钩子**：
   - **只允许上面 4 个标准名字**，其他名字 `On` / `Emit` 都返回 `events.unknown_hook`，防止各模块私下发明新钩子、绕开登记接口。
   - 按登记顺序依次调用；每个处理函数单独限时 30 秒，并兜底捕获 panic（当作这个处理函数出错，03 号第三节第 6 条）。
   - `site.before_delete`、`app.before_uninstall`（名字带 `before_` 的）：**任一处理函数出错就停下**，后面的不再调用，返回 `events.hook_rejected`，并保留出错模块的统一错误（让页面能说清是哪个模块、为什么不同意）。
   - `cert.renewed`、`app.after_uninstall`：全部调用，出错只写日志（打码），`Emit` 返回 nil。
   - `data` 只放编号、域名、软件名这类普通信息，**禁止放秘密**；README 里写明。
4. **T-08**：登记一个 `FAKE_SECRET_` 开头的假秘密，让它出现在进度消息、审计各字段、钩子处理函数返回的错误里，测试结束检查：订阅者收到的事件、`core_audit` 表里的全部行、日志输出（用写到内存的 `slog` 处理器捕获）都找不到它的明文。
5. 测试：审计用临时目录里的真 SQLite（`store.Open(ctx, config.ForRoot(t.TempDir()))`）；推送测试覆盖“慢订阅者不拖慢发布”“丢最旧一条”“取消后不再收到”；钩子测试覆盖“before_ 被拒绝时后面的不执行”“after_ 出错不影响其他”“panic 被兜住”“超时”“未知名字”。

### 6. errs（配套）

新增编号（默认说明可以调整措辞，编号不能改）：

| 编号 | 出了什么事 | 你该怎么做 |
|---|---|---|
| `host.read_failed` | 读取主机信息失败 | 请把日志发给我 |
| `host.unsupported` | 这台机器上不支持读取这项信息 | 请把日志发给我 |
| `host.public_ip_unknown` | 没能自动查到服务器的公网 IP | 请在系统设置里手动填写公网 IP |
| `svc.invalid_name` | 服务名称不对，已拒绝 | 请把日志发给我 |
| `svc.action_failed` | 操作系统服务失败 | 查看该服务的最近日志 |
| `svc.invalid_unit` | 服务文件内容不对，已拒绝 | 请把日志发给我 |
| `events.unknown_hook` | 使用了没有登记的事件钩子 | 请把日志发给我 |
| `events.hook_rejected` | 有模块不同意这次操作，已停止 | 按提示先处理相关内容后再试 |

同时更新 errs 的 README 编号表和相关测试。已有编号一个都不能改。

### 7. 通用要求

- 每个新包放中文 `README.md`：做什么、对外函数、依赖谁、有哪些设置项（03 号第八节）；三个包的 `doc.go` 去掉“目前只是空包”的说明。
- 覆盖率：`host`、`svc`、`events` 每个都要 ≥ 80%（covercheck 逐包判定）；改动过的 `config`、`errs` 不能跌破 80%。
- 每个对外函数至少一个正常情况、一个出错情况的测试；测试不联网（本地假服务器除外）、不需要 root、不执行真实系统命令、不改系统文件，**在 Windows 上也要能跑通**（Unix 才有的部分用构建标签或 `runtime.GOOS` 跳过，并保证 Linux 上覆盖率达标）。
- 测试里的假秘密一律以 `FAKE_SECRET_` 开头；测试清理统一用 `t.Cleanup(...)`，不要 `defer` 调用带返回值的函数（staticcheck SA9010）。
- gofmt 踩坑提醒：函数调用括号里的 `+ - * /` 两边不加空格（例如 `f("a"+b)`）。
- 注释和给人看的文字都用中文，写“为什么这样做”。
- 新写文件一律 LF 换行、制表符缩进、行尾无空格、UTF-8 无 BOM。
- 不新增第三方依赖，`go.mod`、`go.sum` 不能有变化。

## 四、可以改的文件（白名单）

```
internal/core/host/**
internal/core/svc/**
internal/core/events/**
internal/core/config/**（只许新增字段、常量、登记项及对应测试和 README，不改已有内容）
internal/core/errs/codes.go、internal/core/errs/errs_test.go、internal/core/errs/README.md（只许新增编号）
README.md（根目录，只改“当前进度”和第三方依赖的说明）
docs/deliveries/core-03.md
```

**只读**：其余全部，包括 `go.mod`、`go.sum`、`tools/`、`.github/`、`cmd/`、`docs/` 下其他文件、`.gitignore`、`.gitattributes`、其他 5 个已完成包，以及 `jobs`、`guard` 的 doc.go。觉得别处需要改，写“修改申请”放进交付单。

## 五、已经可以用的地基功能

`config`、`errs`、`clock`、`secret`、`execx`（含 `Fake`）、`safefile`（`Apply`、`WriteAtomic`、`WriteAtomicKeepOwner`、`CreateAtomic`）、`store`（`Open`、`Exec`、`Query`、`Tx`、设置项、加密）。各自的用法见对应 README，重点记住：

- `store.Tx` 的回调里不能再调用 `db.Exec` / `db.Tx`（单写连接，会卡死）；
- `execx` 退出码非 0 一律返回 `execx.failed`，`Result` 里仍带退出码和输出；
- `store` 的 001 建表脚本已冻结，本次**不需要**也**不允许**新增表。

## 六、交付要求

1. 交付单按 03 号第七节格式写，额外包含：
   - 每个包的对外函数清单（一行一个，中文说明）；
   - svc 服务文件的转义规则和生成样例（直接贴 testdata 里的一份标准答案）；
   - SSH 端口三处来源在 Debian 12 和 Ubuntu 24 上各自预计会取到什么；
   - “本机验证步骤”：项目主人在 Windows PowerShell 里按顺序复制执行的命令（多条用 `;` 连接，不用 `&&`；`-coverprofile=coverage.out` 这类带等号的参数要加引号），以及每条应该看到什么；本机不跑 `-race`，数据竞争检测以 GitHub 为准；
   - “GitHub 验证步骤”：推到 `dev/core` 后 9 项检查应该各是什么结果，第 2 项里 host、svc、events 预计覆盖率；
   - 一个“故意违规的自测方法”：例如把 SSH 端口兜底的 22 去掉，第 2 项应该变红；
   - “建议的提交拆分”：一次提交只做一件事（config 一次、errs 一次、每个包一次、README 一次、交付单最后一次），列出每次 `git add` 的路径和中文提交说明（格式 `[core] 做了什么`）。
2. 本次没有可以装到 VPS 上的功能，“真机验证步骤”用“本机验证步骤 + GitHub 验证步骤”代替。

## 七、本机基线检查结果（总指挥派发前补充）

项目主人于 2026-12-16 在本机（Windows 11、go1.27.5 windows/amd64、`dev/core` @ `ca9c0cd`）跑完第 0 步：

| 检查 | 结果 |
|---|---|
| `go vet ./...` | ✅ 无问题 |
| `go test ./...`（本机不加 `-race`） | ✅ 全部通过：clock 97.3%、config 100%、errs 100%、execx 100%、safefile 92.4%、secret 98.9%、store 90.4%（Windows 上没有只在 Windows 失败的测试，**白名单不需要扩大**） |
| covercheck、depcheck、forbidscan、secretscan | ✅ 全部通过 |
| `gofmt -l .` | ⚠ 列出 67 个 Go 文件，原因不是代码格式，而是本机副本是早年取出的 Windows 换行（CRLF）；仓库里存的是 LF（GitHub 第 1 项一直是绿的）。`git checkout-index --force --all` 没能把它们改回来，总指挥已直接把本机 103 个 CRLF 文本文件逐字节改回 LF（只换行符，内容不变），改完后本机已没有 CRLF 文件 |

开发智能体开工前，以 `gofmt -l .` 输出为空、`git status` 只多出本开工包为准。新写的文件一律 LF。
