# clock：时间与时区

## 做什么

需求 F1-10、宪法第 31 条：数据库和接口里一律存 UTC；显示给人看和定时一律按面板时区（设置项 `settings.timezone`，默认北京时间 `Asia/Shanghai`）。

- 时区数据库用 `time/tzdata` 打包进程序（约 450KB），最小化系统和 Windows 测试机上没有时区数据也能用。
- 代码里不写死任何时差，夏令时由时区数据库自动处理。
- 时区名称无效或读取失败时退回 `Asia/Shanghai`，同时返回 `clock.invalid_timezone`，程序照常运行、不崩溃。
- clock 不导入 store：面板时区由调用方用 `ZoneFunc` 传进来（store 提供 `TimezoneSource()`），避免两个包互相导入。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Now()` | 当前时间（UTC） |
| `ZoneFunc` | "取面板时区名称"的函数类型，返回空字符串表示用默认时区 |
| `New(取时区函数)` | 创建时钟；传 nil 表示一律用默认时区 |
| `(*Clock).WithNow(函数)` | 返回固定"现在"的副本，给测试用 |
| `(*Clock).Now()` | 当前时间（UTC） |
| `(*Clock).Location()` | 面板时区；无效时退回默认并返回错误 |
| `(*Clock).Format(时间)` | 换成面板时区显示，格式 `2006-01-02 15:04:05` |
| `(*Clock).NextDaily(之后, 时, 分)` | 按面板时区计算下一个"每天 时:分"的时刻（返回 UTC），给 core/jobs 用；恰好等于当前时刻时排到第二天 |
| `LoadLocation(名称)` | 按名称取时区；不接受 `Local` |
| `FormatUTC(时间)` / `ParseUTC(文字)` | 存数据库用的 RFC 3339 UTC 文字，例如 `2026-12-16T01:20:00Z` |
| `DisplayLayout` | 显示格式 |

## 依赖

`core/config`（默认时区）、`core/errs`。

## 设置项

读取 `settings.timezone`（通过调用方提供的 `ZoneFunc`），本包自己不读写数据库。
