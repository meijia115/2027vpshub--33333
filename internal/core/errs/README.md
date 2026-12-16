# errs：统一的中文错误

## 做什么

全项目统一的错误格式（02 号第二节，需求 F1-11）：错误编号 + 出了什么事 + 你该怎么做，外加只进日志的技术细节；以及常用错误编号表。

- `Error()` 给日志用：编号 + 出了什么事 + 打码后的技术细节。
- `ToPublic()` 给网页用：只有编号、出了什么事、你该怎么做，**永远不带技术细节**；不是统一错误的一律显示成 `core.internal`。
- 支持 `errors.Is`（按编号判断）、`errors.As` 和包装底层错误。
- 技术细节、出了什么事、你该怎么做在输出前都会经过 `secret.Redact` 打码。打码函数由 secret 包在启动时用 `SetRedactor` 登记过来，这样 errs 不用导入 secret，避免两个包互相导入。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Error` | 统一错误结构：`Code`、`What`、`Fix`、`Detail`，另加 `Err`（被包装的底层错误） |
| `New(编号, 出了什么事, 你该怎么做)` | 生成统一错误；说明为空时用编号表里的默认说明；编号格式不对时改用 `core.internal` 并记进 Detail |
| `Wrap(底层错误, 编号, 出了什么事, 你该怎么做)` | 生成包装了底层错误的统一错误，Detail 自动记下底层错误的文字 |
| `(*Error).WithDetail(细节)` | 返回带上技术细节的副本 |
| `(*Error).WithErr(底层错误)` | 返回包装了底层错误的副本 |
| `(*Error).Error()` | 给日志看的文字（已打码） |
| `(*Error).Unwrap()` / `(*Error).Is()` | 支持 errors.Is / errors.As |
| `Public`、`ToPublic(错误)` | 给网页用的错误（JSON 字段 `code`、`what`、`fix`） |
| `CodeOf(错误)` | 取错误编号，不是统一错误时返回空 |
| `Is(错误, 编号)` | 判断错误链里有没有这个编号 |
| `ValidCode(编号)` | 检查编号是否为"模块名.原因"（小写英文、数字、下划线） |
| `Lookup(编号)`、`Codes()` | 查编号表 |
| `SetRedactor(函数)` | 登记打码函数（由 secret 包调用，其他包不用管） |

## 常用错误编号表

编号一旦用上**不得改名**（网页和文档会按编号显示帮助）。下表是默认说明，调用方可以在 `New` 里写更具体的说明。

| 编号 | 出了什么事（默认说明） | 你该怎么做（默认说明） |
|---|---|---|
| `core.invalid_argument` | 填写的内容或调用参数不对 | 请检查填写的内容后重试 |
| `core.not_found` | 要找的内容不存在 | 请刷新页面后重试；仍然找不到请把日志发给我 |
| `core.conflict` | 和正在进行的操作冲突 | 请等当前操作完成后再试 |
| `core.internal` | 面板内部出错了 | 请把日志发给我 |
| `core.canceled` | 操作已被取消 | 需要的话请重新操作 |
| `fetch.all_sources_failed` | 从 FTP 和 GitHub 都没能下载到需要的文件 | 检查服务器能否上网，稍后再试 |
| `fetch.checksum_mismatch` | 下载的文件和存档指纹不一致，已停止安装 | 稍后重试；多次出现请检查仓库文件是否被改动 |
| `firewall.lockout_blocked` | 这条规则会挡住 SSH 端口，已拒绝 | 换一个端口，或不要对 SSH 端口下拒绝规则 |
| `edge.selfcheck_failed` | 切换后从 443 访问不到面板，已自动恢复原来的设置 | 查看任务日志里的检查结果 |
| `config.invalid_path` | 路径不安全或格式不对，已拒绝 | 路径里不能有 ..、斜杠或空名字，请检查后重试 |
| `config.invalid_setting_key` | 设置项名称格式不对 | 设置项名称要写成"模块名.设置名"，只用小写英文、数字和下划线 |
| `clock.invalid_timezone` | 面板时区名称无效，已改用北京时间（Asia/Shanghai） | 请在系统设置里重新选择时区 |
| `clock.invalid_schedule` | 定时时间不对 | 小时要在 0～23 之间，分钟要在 0～59 之间 |
| `secret.key_invalid` | master.key 读不出来或长度不对，为了不让已加密的数据作废，面板已停止使用它 | 不要删除或覆盖 master.key；请从备份恢复原来的 master.key 后再启动 |
| `secret.key_write_failed` | 无法创建 master.key | 请检查数据目录的权限和硬盘剩余空间 |
| `secret.encrypt_failed` | 加密数据失败 | 请把日志发给我 |
| `secret.decrypt_failed` | 加密保存的数据解不开 | master.key 可能被换过；请从备份恢复原来的 master.key |
| `secret.hash_invalid` | 保存的密码格式不对，无法验证 | 请用 vps password 命令重置密码 |
| `secret.random_failed` | 生成安全随机数失败 | 请稍后重试；多次出现请把日志发给我 |
| `execx.not_allowed` | 要执行的程序不在允许名单里，已拒绝 | 请把日志发给我 |
| `execx.timeout` | 系统命令执行超时，已强制结束 | 稍后重试；多次出现请把日志发给我 |
| `execx.failed` | 系统命令执行失败 | 查看任务日志里的命令输出 |
| `execx.canceled` | 系统命令被取消，已强制结束 | 需要的话请重新操作 |
| `safefile.write_failed` | 写入文件失败，原来的文件没有改动 | 请检查硬盘剩余空间和目录权限 |
| `safefile.check_failed` | 新配置没通过检查，原来的配置没有改动 | 查看任务日志里的检查结果，修改后再保存 |
| `safefile.reload_failed` | 新配置生效时服务重载失败，已自动换回原来的配置 | 查看任务日志里的服务日志 |
| `safefile.verify_failed` | 新配置生效后服务不正常，已自动换回原来的配置 | 查看任务日志里的检查结果 |
| `safefile.rollback_failed` | 新配置失败，换回原来的配置也失败了，需要手动处理 | 请立即把日志发给我，不要再做其他改动 |
| `store.open_failed` | 打不开面板数据库 | 请检查数据目录的权限和硬盘剩余空间 |
| `store.migrate_failed` | 数据库升级失败，已停止启动以免数据出错 | 请把日志发给我，不要手动修改数据库 |
| `store.query_failed` | 读写面板数据库失败 | 请稍后重试；多次出现请把日志发给我 |
| `host.read_failed` | 读取主机信息失败 | 请把日志发给我 |
| `host.unsupported` | 这台机器上不支持读取这项信息 | 请把日志发给我 |
| `host.public_ip_unknown` | 没能自动查到服务器的公网 IP | 请在系统设置里手动填写公网 IP |
| `svc.invalid_name` | 服务名称不对，已拒绝 | 请把日志发给我 |
| `svc.action_failed` | 操作系统服务失败 | 查看该服务的最近日志 |
| `svc.invalid_unit` | 服务文件内容不对，已拒绝 | 请把日志发给我 |
| `events.unknown_hook` | 使用了没有登记的事件钩子 | 请把日志发给我 |
| `events.hook_rejected` | 有模块不同意这次操作，已停止 | 按提示先处理相关内容后再试 |
| `jobs.low_memory` | 服务器空闲内存不够，任务推迟 30 分钟后仍无法执行 | 关掉暂时不用的软件后再试 |
| `jobs.interrupted` | 面板重启，这个任务被中断了 | 需要的话请重新操作 |
| `guard.busy` | 上一个危险改动还在等你确认，请先确认或恢复它 | 在页面顶部的倒计时条上点“确认保留”或“立即恢复” |
| `guard.apply_failed` | 改动没能生效，已恢复原来的设置 | 查看任务日志里的原因 |
| `guard.selfcheck_failed` | 改动后自检不通过，已自动恢复原来的设置 | 查看任务日志里的检查结果 |
| `guard.token_invalid` | 确认链接已失效（已用过、已过期或不正确） | 如果设置已经恢复，请重新操作一次 |
| `guard.persist_failed` | 设置已保留，但没能保存到硬盘，服务器重启后会回到原来的设置 | 请把日志发给我 |
| `guard.restore_failed` | 自动恢复失败，需要手动处理 | 请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset |
| `guard.unknown_kind` | 使用了没有登记的危险改动类型 | 请把日志发给我 |

其中 `fetch.*`、`firewall.*`、`edge.*` 四个是 02 号第二节的示例编号，先登记在这里，由对应模块以后使用。

## 依赖

不依赖任何项目包（地基最底层）。

## 设置项

无。
