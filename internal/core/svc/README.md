# core/svc：系统服务管理（F1-08）

## 做什么

通过 `systemctl`、`journalctl` 管理系统服务：启动、停止、重启、重载、开机自启开关、读取状态、读取最近 N 行日志，
以及按固定模板写服务文件、卸载服务。所有命令都经过 `execx.Runner`，程序名 + 参数列表，不经过 shell。

## 对外函数

| 函数 | 说明 |
|---|---|
| `New(r, p)` | 创建 Manager；内部的 safefile.Applier 用 Manager 自己做重载者 |
| `Start` / `Stop` / `Restart` | `systemctl start/stop/restart <名称>.service` |
| `Reload` | `systemctl reload-or-restart`；同时满足 `safefile.Reloader` |
| `Enable` / `Disable` | 只改开机自启，不顺带启停（不加 `--now`） |
| `DaemonReload` | `systemctl daemon-reload` |
| `Status` | `systemctl show ... --property=LoadState/ActiveState/SubState/UnitFileState/MainPID`，返回 `Status`（含中文说明） |
| `Logs` | `journalctl --unit=<名称> --lines=<N> --no-pager --output=short-iso --quiet`；N 为 0 时 100，小于 1 按 1，大于 500 按 500 |
| `RenderUnit` | 按固定模板生成服务文件内容（不写盘），给 WriteUnit 和对照测试用 |
| `WriteUnit` | 生成并经 safefile 写入 `SystemdUnitDir/<名称>.service`（0644） |
| `RemoveUnit` | 停止 → 取消自启 → 删除服务文件和备份 → daemon-reload；服务已不存在时只清理文件 |

## 规则

- 服务名：去掉 `.service` 后要符合 `^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$`，内部统一补上 `.service`；不合格返回 `svc.invalid_name`，不执行任何命令。
- 服务没在运行是一种状态，不是错误；`Status.Summary` 给出“运行中”“已停止”“启动失败”“没有安装”等。
- 启停失败返回 `svc.action_failed`，What 写明动作和服务名，Fix 是“查看该服务的最近日志”，命令细节在 Detail。
  启动卡住超过 60 秒由 execx 的超时兜底（`execx.timeout` 被包装在 `svc.action_failed` 里）。
- 写服务文件不设 safefile 的 `Check`（临时文件名不以 `.service` 结尾，systemd 的检查工具不认），
  改为 `Verify`：`daemon-reload` 后用 `systemctl show <名称> --property=LoadState` 确认是 `loaded`，不是就由 safefile 换回旧文件；
  `Apply` 失败后再 `daemon-reload` 一次（尽力而为，失败只写日志）。`Spec.Reload` 留空：只写文件，不重启服务。

## 服务文件模板与转义规则

固定写死、调用方不能改：`[Unit]` 的 `StartLimitIntervalSec=0`，`[Service]` 的 `Restart=always`、`RestartSec=3`，
`[Install]` 的 `WantedBy=multi-user.target`。`Type` 默认 `simple`，只收 `simple`、`exec`、`forking`、`notify`
（不收 `oneshot`：它和 `Restart=always` 冲突）。故意不提供写环境变量值的字段，秘密一律放 `EnvironmentFile` 指向的 0600 文件。

| 字段 | 规则 |
|---|---|
| 全部字段 | 拒绝换行、回车、其他控制字符以及 U+2028/U+2029（防止注入额外配置行），返回 `svc.invalid_unit` |
| `Description` | 不能为空、不能含 `\`（行尾 `\` 会被当成续行）、首尾不能有空白；`%` 写成 `%%` |
| `ExecStart[0]`、`WorkingDirectory`、`EnvironmentFile` | 干净的 Linux 绝对路径，只能含字母、数字和 `_ . / @ + -`，原样写入（因此无需转义） |
| `ExecStart[1:]` 参数 | 每个都加双引号：`\` → `\\`，`"` → `\"`，`$` → `$$`，`%` → `%%`；空格、单引号、分号只是普通字符 |
| `User`、`Group` | 可空（= root）；`^[A-Za-z_][A-Za-z0-9_.-]{0,31}$` |
| `After`、`Wants` | 可空；每项 `^[A-Za-z0-9][A-Za-z0-9_.@-]{0,254}$`，用空格连接 |

对照测试的标准答案在 `testdata/`（LF 换行）：`xray.service`（常见写法）、`escape.service`（全部转义规则和可选字段）。

## 依赖

`config`（`Paths.SystemdUnitDir`、程序登记表里的 systemctl、journalctl）、`errs`、`execx`（只用 `Runner`）、`safefile`。

## 设置项

无。日志器可通过 `Manager.Logger` 指定，为空时用 `slog.Default()`；写进日志的只有统一错误的 `Error()`（已自带打码）。
