# execx：执行系统命令

## 做什么

需求 F1-05，宪法第 26 条。全项目只有这里能执行系统命令（自动检查第 5 项会拦截其他地方导入 `os/exec`）。

- 只接受"程序名 + 参数列表"，不经过 shell，参数里的空格、分号、`$()` 都不会被当成命令解释。
- 程序名必须是干净的绝对路径，或 `config` 登记表里的短名；否则返回 `execx.not_allowed`。
- 默认超时 60 秒，调用方只能缩短；超时返回 `execx.timeout`，取消返回 `execx.canceled`。超时或取消时（Linux）杀掉整个进程组，连同子进程再启动的进程一起结束。
- 退出码不是 0 时返回 `execx.failed`，错误详情里带命令、退出码和最后几行错误输出；出错时 `Result` 里仍然带着已拿到的输出。
- 标准输出、错误输出各最多保留 1 MB，超出截断并注明，防止 1GB 小机器被撑爆。
- 输出和错误详情里已登记的秘密用 `secret.Redact` 打码。
- 子进程不继承面板的环境变量：默认只有 `PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin` 和 `LANG=C.UTF-8`，调用方可以在 `Options.Env` 里另加。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Run(ctx, 程序名, 参数...)` | 用默认设置执行一条命令 |
| `Runner` | "执行系统命令"的接口，其他包只依赖它 |
| `Options` | 超时、额外环境变量、工作目录、输出上限、短名登记表 |
| `New(设置)`、`(*Executor).Run(...)` | 按设置执行 |
| `Result` | 标准输出、错误输出、退出码、是否截断 |
| `Fake` | 假执行器：`Set` / `SetFunc` 预设结果，`Calls` 取调用记录，`Reset` 清空记录；给其他包的测试用，不真的执行命令 |
| `Call`、`HandlerFunc` | 假执行器的调用记录和处理函数 |
| `DefaultTimeout`、`DefaultMaxOutput` | 60 秒、1 MB |

## 测试方法

execx 自己的测试用 Go 常用的"测试程序调用自己"的写法：用 `os.Executable()` 启动测试程序本身，加环境变量开关让它扮演子进程（输出、报错、睡眠）。不调用 `sh`、`echo`、`ls` 等任何真实系统程序。

## 依赖

`core/config`（程序登记表）、`core/errs`、`core/secret`（打码）。

## 设置项

无。
