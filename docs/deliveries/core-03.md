# 交付单：地基 F1 第 3 次（core-03：host、svc、events）

- 日期：2026-12-16
- 分支：`dev/core`（在 `ca9c0cd` 之上）
- 开工包：`docs/开工包/F1-03-core基础工具（下一）.md`
- 编写：总指挥汇总（`config`、`errs`、根目录 `README.md` 由总指挥直接修改；`host`、`svc`、`events` 由 3 个开发子智能体分别完成，各自只改自己的目录）

> 说明：开工包原定由一个开发智能体完成。第一次派出的智能体因单次输出过长中途停止（没有写下任何文件），为避开这个限制，改为三个包各派一个子智能体，文件夹互不重叠；范围、白名单和验收标准都没有变。

## 完成了哪些需求条目

| 编号 | 包 | 内容 |
|---|---|---|
| F1-13 | `internal/core/host` | 系统名称和版本（含是否受支持）、CPU 架构、内存和虚拟内存、硬盘剩余、云厂商识别（GCP）、公网 IPv4/IPv6（只看本机网卡 + GCP 内部信息服务）、SSH 端口（三处取并集，兜底 22）、时间同步 |
| F1-08 | `internal/core/svc` | 启动、停止、重启、重载（同时满足 `safefile.Reloader`）、开机自启开关、daemon-reload、状态、最近 N 行日志、写服务文件（写死“失败自动重启、不限制重启次数”）、卸载服务文件 |
| F1-12 | `internal/core/events` | 任务进度推送（5 种事件类型）、审计日志写 `core_audit`（真实 IP 规范化、秘密打码、限长）、4 个标准事件钩子 |
| T-08 | `events` | 进度推送、审计、钩子出错日志里都看不到假秘密（`t08_test.go`） |
| 配套 | `config` | 新增路径 `OSRelease`、`MemInfo`、`DMIDir`、`SSHDConfig`、`SystemdUnitDir`；程序登记新增 `sshd`、`ss`、`timedatectl` |
| 配套 | `errs` | 新增 8 个编号：`host.read_failed`、`host.unsupported`、`host.public_ip_unknown`、`svc.invalid_name`、`svc.action_failed`、`svc.invalid_unit`、`events.unknown_hook`、`events.hook_rejected` |
| 配套 | 根目录 `README.md` | 更新“当前进度”和第三方依赖说明 |

完成后 F1 进度：14 / 27（F1-01～F1-06、F1-08、F1-10～F1-13、F1-40～F1-42）。

## 改了哪些文件

- 修改：`internal/core/config/paths.go`、`programs.go`、`config_test.go`、`README.md`
- 修改：`internal/core/errs/codes.go`、`README.md`（`errs_test.go` 已有“编号表逐条完整”的测试，新编号自动被检查，未改）
- 修改：`internal/core/host/doc.go`、`internal/core/svc/doc.go`、`internal/core/events/doc.go`（去掉“目前只是空包”）
- 新增 `internal/core/host/`：`host.go`、`os.go`、`mem.go`、`disk_unix.go`、`disk_other.go`、`cloud.go`、`publicip.go`、`ssh.go`、`sshdconfig.go`、`timesync.go`、`snapshot.go`、`README.md` 及测试 `os_test.go`、`mem_test.go`、`disk_unix_test.go`、`disk_other_test.go`、`publicip_test.go`、`metadata_test.go`、`ssh_test.go`、`timesync_test.go`
- 新增 `internal/core/svc/`：`svc.go`、`status.go`、`logs.go`、`unit.go`、`unit_escape.go`、`README.md`、`testdata/xray.service`、`testdata/escape.service` 及测试 `svc_test.go`、`status_test.go`、`unit_test.go`、`unit_write_test.go`
- 新增 `internal/core/events/`：`hub.go`、`audit.go`、`hooks.go`、`README.md` 及测试 `helpers_test.go`、`hub_test.go`、`audit_test.go`、`hooks_test.go`、`t08_test.go`
- 修改：根目录 `README.md`
- 新增：`docs/开工包/F1-03-core基础工具（下一）.md`、本交付单

没有改动 `go.mod`、`go.sum`、`tools/`、`.github/`、其他已完成的 5 个包，以及 `jobs`、`guard` 的 doc.go。没有新增第三方依赖。

## 对外函数清单

### host
- `New(路径, 执行器) *Probe`：创建读取器（网卡地址函数、GCP 信息服务地址、HTTP 客户端是可替换字段，测试用）
- `(*Probe).OS(ctx)`：系统 ID、版本、名称、是否受支持（Debian ≥ 12、Ubuntu ≥ 24.04，按数字比较）
- `Arch()`：CPU 架构
- `(*Probe).Memory(ctx)`：总内存、可用内存、虚拟内存总量和剩余（字节）；缺“可用内存”一项时报错，不拿“空闲内存”冒充
- `DiskFree(路径)`：硬盘总量、可用量（字节）；Linux/macOS 以外返回 `host.unsupported`
- `(*Probe).Cloud(ctx)`：`gcp` 或 `other`，只读本机硬件信息，不联网
- `(*Probe).PublicIPs(ctx)`：先看网卡公网地址；本机没有公网 IPv4 且是 GCP 时，再问 GCP 内部信息服务；都没有返回 `host.public_ip_unknown`
- `(*Probe).SSHPorts(ctx)`：SSH 端口，永远不返回错误，最少给出 `[22]`
- `(*Probe).TimeSync(ctx)`：时间是否已同步、是否开了自动对时
- `(*Probe).Snapshot(ctx)`：以上全部汇总，某一项失败只记在该项，整体不失败

### svc
- `New(执行器, 路径) *Manager`
- `Start` / `Stop` / `Restart` / `Reload`（reload-or-restart）/ `Enable` / `Disable` / `DaemonReload`
- `Status(ctx, 名称)`：是否存在、运行状态、子状态、是否开机自启、主进程号、中文说明；服务没在运行是一种状态，不是错误
- `Logs(ctx, 名称, 行数)`：最近 N 行日志（0 当 100，最少 1，最多 500）
- `RenderUnit(规格)`：按固定模板生成服务文件内容
- `WriteUnit(ctx, 规格)`：经 `safefile.Apply` 写服务文件，系统读不出来就自动换回旧文件
- `RemoveUnit(ctx, 名称)`：停止 → 取消自启 → 删服务文件和备份 → daemon-reload

### events
- `NewHub(日志器)`、`(*Hub).Subscribe()`（返回通道、取消函数、错误）、`Publish`、`Progress`、`Done`
- `NewAuditor(数据库, 时钟)`、`(*Auditor).Audit(...)`、`(*Auditor).List(ctx, 每页条数, 上一页最后编号)`
- `NewHooks(日志器)`、`(*Hooks).On(钩子名, 模块名, 处理函数)`、`(*Hooks).Emit(ctx, 钩子名, 数据)`
- 常量：5 种事件类型 `Type*`、4 个钩子 `Hook*`、`BufferSize`（64）、`MaxSubscribers`（32）、`MaxFieldLen`（512）、`MaxListLimit`（500）、`HookTimeout`（30 秒）

## 重点做法（大白话）

1. **SSH 端口（防火墙“永远放行 SSH”的根本）**：同时看三处，合在一起用，宁可多、不能少——
   - SSH 实际生效的配置（`sshd -T`；取不到时读配置文件及其 Include 的文件）；
   - 系统代为监听的 `ssh.socket`（**只在它已启用时**才算）；
   - 正在监听的端口里进程名是 `sshd` 的（`ss -Htlnp`）。
   三处都没取到就用 22，永远不会报错。预计结果：

   | 系统 | sshd -T | ssh.socket | ss | 最终 |
   |---|---|---|---|---|
   | Debian 12（默认） | 22 | 没启用，不算 | sshd 监听 22 | `[22]` |
   | Ubuntu 24（默认） | 22 | 已启用，监听 22 | 监听进程是 systemd，不算 | `[22]` |

   改过端口时三处取并集。
2. **公网 IP**：按项目主人的选择，只看本机网卡和 GCP 内部信息服务（固定地址、2 秒超时、不走代理、不跟随跳转、回应头必须是 Google、最多读 64 字节、内容必须是公网 IPv4），**不访问任何外部网站**。
3. **服务文件模板**（标准答案 `internal/core/svc/testdata/escape.service`）：

   ```
   # 由 VPS Hub 生成，请不要手动修改，改了会被覆盖
   [Unit]
   Description=演示 100%% 转义
   After=network.target xray.service
   StartLimitIntervalSec=0

   [Service]
   Type=exec
   User=demo
   Group=demo
   WorkingDirectory=/opt/vps-hub/data/demo
   EnvironmentFile=/etc/vps-hub/demo.env
   ExecStart=/opt/vps-hub/apps/demo/1.0/demo "C:\\dir" "say \"hi\"" "$$HOME" "50%%" "a b;c 'x'" ""
   Restart=always
   RestartSec=3

   [Install]
   WantedBy=multi-user.target
   ```

   转义规则：每个参数都加双引号；`\` 写成 `\\`，`"` 写成 `\"`，`$` 写成 `$$`，`%` 写成 `%%`；说明文字里的 `%` 也写成 `%%`；所有字段拒绝换行等控制字符；路径只允许字母、数字和 `_ . / @ + -`。`StartLimitIntervalSec=0`、`Restart=always`、`RestartSec=3` 写死，调用方改不了；不提供直接写环境变量值的字段，需要秘密的软件只能用 0600 的 `EnvironmentFile`。
4. **进度推送**：每个网页一条 64 格的“传送带”，满了丢最旧的一条，绝不卡住面板；最多同时 32 个网页；发出前打码。
5. **审计**：先打码再截断（顺序反了秘密会被截成半截认不出来），IP 统一写法，访客 IP 可为空。
6. **钩子**：只认 4 个标准名字；“删除前 / 卸载前”任一模块不同意就停下并说清是哪个模块；“续期后 / 卸载后”出错只记日志；每个处理函数限时 30 秒、崩溃被兜住。

## 测试

项目主人 2026-12-16 在本机（Windows 11、go1.27.5）实测：

| 检查 | 结果 |
|---|---|
| `gofmt -l .` | ✅ 没有输出 |
| `go vet ./...` | ✅ 没有输出 |
| `go test -count=1 ./...` | ✅ 全部 ok |
| 覆盖率（covercheck） | ✅ host 99.0%、svc 100.0%、events 97.9%；config 100%、errs 100%，其余已有包不变 |
| depcheck、forbidscan、secretscan | ✅ 全部通过 |

本机没有跑 `-race`（Windows 上需要 C 编译器），数据竞争检测以 GitHub 为准。Windows 上 `disk_unix.go` 不参与编译，Linux 上的覆盖率以 GitHub 为准（子智能体预计 host 在 88% 以上）。

## 总指挥审查记录

逐行看过 `host/ssh.go`、`host/publicip.go`、`svc/unit.go`（WriteUnit、RemoveUnit）、`svc/unit_escape.go`、`events/hub.go`、`events/hooks.go`、`events/audit.go`，对照开工包第三节逐条核对，没有发现致命、严重或一般问题。

子智能体提出的疑问，总指挥决定如下：

| # | 疑问 | 决定 |
|---|---|---|
| 1 | `Subscribe` 多返回一个错误（超过 32 个时返回 `core.conflict`） | ✅ 同意，开工包里的写法只是“建议形状”，F5 做 `/api/events` 时按此调用 |
| 2 | 推送时任务编号、模块名也打码 | ✅ 同意，比要求更严 |
| 3 | 审计的 `action` 只要求不为空，不强制“模块名.动作”格式 | ✅ 暂这样；调用方约定在 README 写明，F3 登录模块开工时再看要不要收紧 |
| 4 | 钩子处理超时用 `core.internal`，不单独设编号 | ✅ 同意，What 里已写明是哪个模块超时 |
| 5 | `guard.pending` / `guard.reverted` / `alert` 没有便捷函数 | 留到 core-04：做 guard 时如需要，把 `events` 的便捷函数一并列入白名单 |
| 6 | 公网判断不排除测试专用的文档保留段 | ✅ 同意，真实网卡上不会出现这些地址 |
| 7 | `TimeSync` 失败时 `Known=false` 并带 `host.read_failed` | ✅ 同意；`Snapshot` 里只记在这一项，不影响整体 |
| 8 | 服务类型不收 `oneshot`；说明不许反斜杠；路径不许空格和 `%` | ✅ 同意，`oneshot` 和“失败自动重启”互相矛盾 |
| 9 | 卸载服务时服务已不存在就只删文件，顺带删备份 | ✅ 同意，方便卸载失败后重试 |
| 10 | `WriteUnit` 失败直接返回 safefile 的错误（错误链里带 svc 编号） | ✅ 同意，safefile 的编号已经说清“已换回原来的配置” |
| 11 | 日志行数 0 当 100、负数当 1、超过 500 当 500 | ✅ 同意 |

## 本机验证步骤（Windows PowerShell）

```powershell
cd C:\Users\Administrator\Desktop\vpshub; gofmt -l .; go vet ./...; go test -count=1 "-coverprofile=coverage.out" ./...; go run ./tools/covercheck -profile coverage.out -root .; go run ./tools/depcheck -root .; go run ./tools/forbidscan -root .; go run ./tools/secretscan -root .
```

应该看到：`gofmt`、`go vet` 没有输出；每个有测试的包都是 `ok`；covercheck 里 host、svc、events 都是“［达标］”；最后三项都写“通过”。（已实测一致。）

## GitHub 验证步骤

推到 `dev/core` 后，在 Actions 页面看本次提交的“自动检查”，9 项应全部绿色：

| # | 检查 | 预计 |
|---|---|---|
| 1 | 格式与静态检查（含 staticcheck） | ✅（gofmt、vet 本机已过；staticcheck 本机没跑，我预计会通过） |
| 2 | 测试与覆盖率（含 `-race`） | ✅ host 约 90% 以上、svc 约 100%、events 约 98% |
| 3 | 双架构编译与静态链接、两次编译一致 | ✅ 没有新增依赖、没有 cgo |
| 4～6 | 依赖规则、禁用写法、秘密扫描 | ✅ 本机已过 |
| 7 | 依赖清单 | ✅ `go.mod`、`go.sum` 没变 |
| 8、9 | 安装脚本、网页资源 | ✅ 跳过 |

我不确定的两处：staticcheck（本机没装）和 Linux 上的 `-race`。如果变红，CI 会列出文件和行号，再改一轮。

## 故意违规的自测方法（试完记得改回来）

| 改动 | 应该变红的测试 |
|---|---|
| `host/ssh.go` 里删掉“三处都没取到就返回 22”那段 | 第 2 项：`TestSSHPortsAllFailFallback` 等 |
| `host/publicip.go` 里去掉回应头 `Metadata-Flavor` 检查 | 第 2 项：`TestPublicIPsGCPBadAnswers` |
| `svc/unit.go` 里删掉 `Restart=always` 那行 | 第 2 项：`TestRenderUnitGolden`、`TestRenderUnitFixedPolicy` |
| `svc/unit_escape.go` 里删掉 `$` 的转义 | 第 2 项：`TestQuoteArg` 和 escape.service 对照 |
| `events/hub.go` 里删掉对 `Message` 的打码 | 第 2 项：`TestT08NoSecretLeaks` |
| `events/hooks.go` 里删掉“before_ 出错就停下” | 第 2 项：`TestBeforeHookStopsOnFirstError` |

## 建议的提交拆分

| 次序 | `git add` | 提交说明 |
|---|---|---|
| 1 | `internal/core/config` | `[core] config：新增主机信息与服务文件路径，登记 sshd、ss、timedatectl` |
| 2 | `internal/core/errs` | `[core] errs：新增 host、svc、events 错误编号` |
| 3 | `internal/core/host` | `[core] host：读取系统、内存、硬盘、云厂商、公网 IP、SSH 端口、时间同步（F1-13）` |
| 4 | `internal/core/svc` | `[core] svc：系统服务启停、状态、日志与服务文件写入（F1-08）` |
| 5 | `internal/core/events` | `[core] events：进度推送、审计日志、事件钩子与 T-08 打码测试（F1-12）` |
| 6 | `README.md` | `[core] 根目录说明：更新当前进度与第三方依赖` |
| 7 | `docs/开工包/F1-03-core基础工具（下一）.md`、`docs/deliveries/core-03.md` | `[docs] core-03 开工包与交付单` |

## 没做完 / 有疑问的地方

1. `jobs`、`guard` 按计划留到 core-04。
2. `ss` 只认进程名正好是 `sshd`；很旧的 `ss` 版本打印的无方括号 IPv6（`:::22`）不认，由另外两处兜住。
3. 钩子处理函数如果不理会超时信号，它会在后台跑完但结果被丢弃（Go 没法强制结束），README 已写明。
4. `host.Info` 里的错误是原始错误类型，以后 `vps status` 和概览页显示时由调用方转成给人看的格式。
