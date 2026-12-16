# jobs：后台任务和定时任务

## 做什么

需求 F1-09：耗时操作（装软件、续证书、清理记录）放到后台执行，网页立刻拿到任务编号，之后用 `GET /api/tasks/<id>` 和实时推送看进度。

- **任务编号**：`secret.RandomID()`（32 位十六进制）。每个任务一行 `core_tasks`：创建时 `pending`，开始执行 `running`，结束 `succeeded` / `failed`，面板重启或停止时没跑完的是 `interrupted`。时间一律存 UTC。
- **失败信息**：`error_code`、`error_what`、`error_fix` 来自 `errs.ToPublic`，**绝不存 Detail**。
- **结果**：`Run` 的返回值转成 JSON 存进 `result`；`nil` 不存；超过 64KB 或转不了 JSON 时不存原文，改存一句说明（JSON 字符串），并写一行日志。
- **同名不并发**：手动 `Submit` 碰到同名在跑返回 `core.conflict`（“这个操作正在进行，请等它完成”），不建任务行；定时任务碰到同名在跑就跳过这一次，写一行日志。
- **内存不够**：执行前取一次可用内存，小于 `MinFreeMB` 时推迟 10 分钟再看，期间任务行保持 `pending`，并推送“内存不够，10 分钟后再试”。
  - 手动任务最多推迟 3 次（共 30 分钟），仍不够就失败，错误 `jobs.low_memory`；
  - 定时任务一直推迟到够为止；推迟期间正常排期照样到点，但会按“同名在跑”跳过，所以不会越积越多；
  - 取内存失败时不推迟、照常执行，写一行日志（宁可执行，也不能让证书续期这类任务永远不跑）。
- **定时**：`Daily` 按面板时区用 `clock.NextDaily` 算下一次，每次到点后重新计算，所以面板时区改了以后，下一次排期就按新时区；`Every` 最短 1 分钟。同名只能登记一次。`Start` 前后登记的都会排上。
- **兜底**：每个任务在自己的协程里执行，panic 被拦下，按 `core.internal` 失败，面板不崩溃；结束时调用 `events.Hub.Done`。
- **重启**：启动时先调用 `MarkInterrupted`，把上次留下的 `pending`、`running` 标成 `interrupted`（补上结束时间和 `jobs.interrupted`）。
- **清理旧记录**：`Start` 时自动登记内部任务 `core.tasks_cleanup`，每天 04:30（面板时区）删除 30 天前已结束的任务，并只保留最新 5000 条已结束任务；正在进行的任务不删。
- **单写连接**：所有写库都用 `db.Exec`，不在 `db.Tx` 里再写。
- 任务用管理器自己的上下文执行，不用网页请求的上下文（请求一结束任务就会被取消）；`Stop` 等不及时才取消它。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Job` | 任务说明：任务名（模块名.动作）、发起模块、所需空闲内存（MB）、执行函数 |
| `Progress` | 推送中文进度的函数 |
| `Registry` | 给各模块登记定时任务的接口（`Daily`、`Every`），`*Manager` 满足它 |
| `MemoryFunc` | 取可用内存（字节）的函数 |
| `ProbeMemory(探测器)` | 用 `host.Probe.Memory` 的 `Available` 做 `MemoryFunc` |
| `New(数据库, 时钟, 推送中心, 取内存, 日志)` | 创建管理器；时钟、推送中心、取内存、日志都可以为空 |
| `(*Manager).Submit(ctx, 任务)` | 提交手动任务，立刻返回任务编号，后台执行 |
| `(*Manager).Get(ctx, 编号)` | 读一个任务；查不到返回 `core.not_found` |
| `(*Manager).MarkInterrupted(ctx)` | 启动时把没结束的任务标成 `interrupted`，返回条数 |
| `(*Manager).Daily(任务, 时, 分)` | 每天 时:分（面板时区）执行 |
| `(*Manager).Every(任务, 间隔)` | 固定间隔执行，最短 1 分钟 |
| `(*Manager).Start(ctx)` | 开始跑定时任务（含清理任务） |
| `(*Manager).Stop(ctx)` | 停止接新任务、取消计时器，等正在跑的结束，最多等到 ctx 结束（超时返回 `core.canceled`） |
| `Task` | 任务行，给接口返回用 |
| `Status*` | 五种任务状态 |
| `LowMemoryDelay`、`ManualMaxDeferrals`、`MinInterval`、`MaxResultBytes` | 推迟 10 分钟、手动最多 3 次、最短 1 分钟、结果上限 64KB |
| `CleanupJobName` 等 | 清理任务的名字和时间 |

## 用法

```go
mgr := jobs.New(db, clk, hub, jobs.ProbeMemory(probe), logger)
if _, err := mgr.MarkInterrupted(ctx); err != nil { ... } // 必须在 Start 之前
mod.Jobs(mgr)                                             // 各模块登记定时任务
mgr.Start(ctx)
id, err := mgr.Submit(ctx, jobs.Job{Name: "appstore.install", Module: "appstore", MinFreeMB: 300, Run: install})
...
_ = mgr.Stop(shutdownCtx)
```

## 错误编号

`core.conflict`（同名在跑、重复登记、面板正在停止）、`core.invalid_argument`（缺任务名或执行函数、间隔太短）、`clock.invalid_schedule`（时间超范围）、`core.not_found`、`core.internal`（panic、取随机编号失败）、`core.canceled`（Stop 超时）、`jobs.low_memory`、`jobs.interrupted`、`store.query_failed`。

## 依赖

`core/clock`、`core/errs`、`core/events`、`core/host`、`core/secret`（只用随机编号和打码）、`core/store`。不导入 guard。

## 设置项

不直接读设置；面板时区由传入的 `clock.Clock` 提供。
