# 交付单：地基 F1 第 4 次（core-04：jobs、guard）

- 日期：2026-12-16
- 分支：`dev/core`（在 `b513a89` 之上）
- 开工包：`docs/开工包/F1-04-core基础工具（下二）.md`
- 编写：总指挥汇总。`errs` 新编号由总指挥直接添加；`jobs`、`guard` 各由一个开发子智能体完成（`guard` 另含 `events` 新增的 3 个便捷函数）；`guard` 另经一个只读挑错子智能体复查，修改共 3 轮

## 完成了哪些需求条目

| 编号 | 包 | 内容 |
|---|---|---|
| F1-09 | `internal/core/jobs` | 手动任务和定时任务（每天几点 / 固定间隔，按面板时区）；同名不并发；可声明所需内存，不够就推迟 10 分钟；状态写 `core_tasks`；重启时把进行中的任务标成“已中断”；每天 04:30 清理旧记录 |
| F1-07 | `internal/core/guard` | 先加密存档再动手 → 应用 → 自检 → 等待确认（30～60 秒）→ 超时或失败自动恢复；一次性确认令牌（库里只存指纹）；确认后才落盘；面板重启后接着倒计时或立刻恢复；同一类型同一时间只有一个未确认改动 |
| T-02（地基部分） | `guard` | 用“假防火墙”证明：30 秒不确认自动恢复、模拟重启后照样恢复，恢复后内容和改动前逐字一致 |
| 配套 | `events` | 新增 `GuardPending`、`GuardReverted`、`Alert` 三个推送函数（只新增） |
| 配套 | `errs` | 新增 9 个编号：`jobs.low_memory`、`jobs.interrupted`、`guard.busy`、`guard.apply_failed`、`guard.selfcheck_failed`、`guard.token_invalid`、`guard.persist_failed`、`guard.restore_failed`、`guard.unknown_kind` |

完成后 `internal/core/` 12 个包全部完成，F1 进度：16 / 27（F1-01～F1-13、F1-40～F1-42）。

## 改了哪些文件

- 修改：`internal/core/errs/codes.go`、`README.md`
- 修改：`internal/core/events/hub.go`、`hub_test.go`、`README.md`（只新增）
- `internal/core/jobs/`：`jobs.go`、`submit.go`、`memory.go`、`schedule.go`、`cleanup.go`、`tasks_db.go`、`README.md`、`doc.go`（改）及测试 `helpers_test.go`、`submit_test.go`、`submit2_test.go`、`memory_test.go`、`schedule_test.go`、`tasks_db_test.go`
- `internal/core/guard/`：`guard.go`、`begin.go`、`confirm.go`、`restore.go`、`resume.go`、`startup.go`、`call.go`、`pending.go`、`db.go`、`README.md`、`doc.go`（改）及测试 `helpers_test.go`、`guard_test.go`、`begin_test.go`、`confirm_test.go`、`restore_test.go`、`resume_test.go`、`startup_test.go`、`limits_test.go`、`persist_test.go`、`leak_test.go`、`order_test.go`、`slow_test.go`、`t02_test.go`
- 新增：开工包、本交付单

没有改动 `go.mod`、`go.sum`、`tools/`、`.github/`、`store` 的 001 建表脚本，没有新增 002 脚本和第三方依赖。

## 重点做法（大白话）

### jobs
- 手动任务立刻返回编号、后台执行；同名正在跑时手动提交报“正在进行”，定时任务直接跳过这一次。
- 内存不够：手动任务最多推迟 3 次（共 30 分钟）后报 `jobs.low_memory`；定时任务一直推迟到够为止，期间正常排期会被“同名在跑”挡掉，不会越积越多；读不到内存时照常执行。
- 失败只存给人看的三项（编号、出了什么事、你该怎么做），不存技术细节；结果超过 64KB 只存一句说明。
- 任务崩溃被兜住，面板不会跟着崩。

### guard（宪法第 12 条“永不失联”的核心）
1. **先存档再动手**：改前快照加密存库，截止时间先写成“现在”，再执行改动。改到一半崩了，重启后立刻恢复。
2. **每一步都有时限**：改动最多 60 秒、自检最多 30 秒、恢复最多 60 秒、落盘最多 60 秒；卡住一律按失败恢复。
3. **卡住的那一步事后才做完也不怕**：先恢复一次让人尽快连上，同时占住这类改动，等那一步真正结束再恢复一次，然后才放开。
4. **令牌**：只用一次；库里只存指纹；日志、事件、错误里都显示为 `******`；查不到、过期、用过统一报“确认链接已失效”。
5. **确认后才写硬盘**；每种危险改动登记一个“怎么保存到硬盘”的办法，面板重启后再确认也能保存；确认后、保存前断电，重启后自动补存；实在存不了明确报错，绝不显示成功。
6. **面板重启**（项目主人拍板“接着倒计时”）：启动顺序为“开库 → 接手未确认的改动（先挂起）→ 各模块登记 → 封口 → 对外服务”。模块一登记就处理它的改动：超时的立刻恢复，没到点的接着倒计时（最多 60 秒）；封口时仍没人认领的记失败并提醒用 SSH 自救。同一个改动无论如何只恢复一次。
7. **恢复失败**：记失败并推送提醒“请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset”。
8. **不泄露**：各模块回调返回的错误不带进返回值和数据库，只打码后写日志。

## 测试

项目主人 2026-12-16 在本机（Windows 11、go1.27.5）实测（第 3 轮后）：

| 检查 | 结果 |
|---|---|
| `gofmt -l .`、`go vet ./...` | ✅ 没有输出 |
| `go test -p 1 -count=1 ./...` | ✅ 全部 ok |
| 覆盖率 | ✅ guard 95.6%、jobs 96.0%、events 97.9%，其余包不变 |
| depcheck、forbidscan、secretscan | ✅ 全部通过 |

说明：本机内存紧张时 Go 编译会报“内存不足 / 虚拟内存太小”（显示 build failed，不是测试失败），关掉其他程序并加 `-p 1` 即可。数据竞争检测（`-race`）以 GitHub 为准。

## 挑错复查与处理

只读挑错子智能体按“会不会失联、会不会丢数据、会不会泄露令牌或快照”逐行复查第 1 轮代码，结论：1 致命、2 严重、7 一般、6 建议。总指挥逐条裁定，全部在第 2、3 轮修完：

| 级别 | 问题 | 处理 |
|---|---|---|
| 致命 F1 | 文档规定“先接手未确认改动、后各模块登记”，第 1 轮代码在接手时类型还没登记，会把所有未确认改动记失败、永不恢复 | ✅ 改为“挂起 + 封口”：接手时先挂起，模块登记时再处理，封口时才判失败；不改 02 号文档 |
| 严重 S1 | 改动、自检卡住时没有时限，改动会一直生效 | ✅ 加 60 秒 / 30 秒上限，超时按失败恢复 |
| 严重 S2 | 面板重启后再确认，没有落盘却显示成功 | ✅ 每种改动登记“怎么保存到硬盘”，重启后也能保存，断电补存，存不了明确报错 |
| 一般 G1～G7 | 两次接手交错会恢复两次；恢复超时后旧快照可能晚到覆盖新改动；重启后倒计时没有上限；恢复成功但写库失败后类型一直被占；落盘跟随网页取消；回调原始错误可能进日志；接手时读库失败没有提醒 | ✅ 全部修完并各自补测试 |
| 建议 A1、A3～A5 | 锁外读取、空快照、令牌打印、Tx 限制说明 | ✅ 已改 |
| 建议 A2 | 令牌打码表只增不删 | 暂不改（`secret` 不在本次白名单）；每次危险改动只多 1 条，影响很小，后续视情况处理 |
| 建议 A6 | 启动时推送的“等待确认”没有网页接收 | 交给 F5：网页加载时主动查询正在等待确认的改动 |
| 总指挥审查补充 | 卡住超时后，回调事后才完成会把改动写回且没人恢复 | ✅ 第 3 轮：等回调真正结束再恢复一次，期间占住类型 |

## 总指挥对子智能体疑问的决定

| 疑问 | 决定 |
|---|---|
| jobs：内存按字节比较；定时任务内存不够一直等；结果超长存一句说明；停止后提交报“面板正在停止”；改时区后已排好的那一次仍按旧时区；停止时等待内存的任务标“已中断” | ✅ 全部同意 |
| guard：确认后等落盘做完才放开这类改动 | ✅ 同意，防止新改动被误存 |
| guard：封口时有失败的改动返回错误 | ✅ 调用方只写日志，面板照常启动 |
| guard：模块登记时最多等约 60 秒处理挂起的改动 | ✅ 可以接受 |
| guard：卡住超时后第一次恢复失败就马上提醒；回调不结束就一直占着；“已自动恢复”只在最终成功时推一次 | ✅ 全部同意，宁可做不了新改动也不冒失联风险 |

## 给后续模块的接线要求（F2、F4、F5 开工时照做）

- 面板启动顺序：开库 → `guard.Resume` → 各模块 `RegisterKind`（含 `Restore`，需要落盘的必须给 `Kind.Persist`）→ `guard.Seal` → 应用防火墙、443 → 启动定时任务（`jobs.MarkInterrupted` 后 `Start`）→ 对外服务。
- 各模块的 `Restore` 必须能重复执行、能覆盖 `Apply` 的结果；回调返回的错误不得包含配置原文或秘密。
- guard 的方法和回调都不能在 `store` 的 `db.Tx` 回调里调用。

## 本机验证步骤（Windows PowerShell）

```powershell
cd C:\Users\Administrator\Desktop\vpshub; gofmt -l .; go vet ./...; go test -p 1 -count=1 "-coverprofile=coverage.out" ./...; go run ./tools/covercheck -profile coverage.out -root .; go run ./tools/depcheck -root .; go run ./tools/forbidscan -root .; go run ./tools/secretscan -root .
```

应该看到：前两项没有输出；全部 ok；covercheck 里 jobs、guard 都“［达标］”；最后三项“通过”。（已实测一致。）

## GitHub 验证步骤

推到 `dev/core` 后 9 项应全部绿色。本机没跑的是 staticcheck 和 `-race`，我预计会通过；变红时按 CI 列出的文件和行号再改一轮。

## 故意违规的自测方法（试完记得改回来）

| 改动 | 应该变红的测试 |
|---|---|
| `guard/begin.go` 把“先存档”挪到 Apply 之后 | `order_test.go` 里“Apply 时库里已有 pending 行”的测试 |
| `guard/startup.go` 里 Resume 直接把未登记类型记失败 | `startup_test.go` 按文档启动顺序的测试 |
| `guard/begin.go` 的 `abortSlow` 里去掉第二次恢复 | `limits_test.go` 的 `TestApplyTimeoutRestores` |
| `guard/db.go` 改成存令牌原文 | `TestSecretsNeverStoredOrLeaked` |
| `jobs` 去掉同名检查 | `submit_test.go` 的同名冲突测试 |

## 建议的提交拆分

| 次序 | `git add` | 提交说明 |
|---|---|---|
| 1 | `internal/core/errs` | `[core] errs：新增 jobs、guard 错误编号` |
| 2 | `internal/core/events` | `[core] events：新增等待确认、已恢复、紧急提醒三个推送函数` |
| 3 | `internal/core/jobs` | `[core] jobs：后台任务与定时任务（F1-09）` |
| 4 | `internal/core/guard` | `[core] guard：危险改动快照、确认、自动恢复与重启续倒计时（F1-07、T-02）` |
| 5 | `docs` | `[docs] core-04 开工包与交付单` |

## 没做完 / 有疑问的地方

1. 令牌打码表只增不删（建议 A2），后续视情况在 `secret` 里处理。
2. 回调如果永远不返回，这类改动就一直被占着，只能重启面板或用救急命令；这是“宁可做不了、不能失联”的取舍。
3. 下一步 core-05：定稿清单（manifest）与下载器（fetch），做完 F1 收尾。
