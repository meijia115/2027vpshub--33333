# config：路径、设置项键名、允许执行的程序

## 做什么

集中定义面板在目标机器上用到的全部路径（01 号第三节）、设置项键名、默认时区和允许执行的程序登记表（需求 F1-01）。
路径不允许散落在其他包里，一律从这里取。xray、caddy 等软件的配置路径在这里只是纯数据常量，core 里没有依赖这些软件的逻辑。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Paths` | 全部路径的结构体（面板程序、数据目录、数据库、master.key、证书目录、软件目录、各软件配置、网站目录、保活目录、下载临时目录；core-03 新增 host、svc 读取的 `OSRelease`、`MemInfo`、`DMIDir`、`SSHDConfig` 和写服务文件的 `SystemdUnitDir`） |
| `Default()` | 返回真实机器上的路径 |
| `ForRoot(root)` | 返回同样结构、全部放在 root 之下的路径，测试用它把一切换到临时目录 |
| `Paths.AppDir(软件名, 版本号)` | `/opt/vps-hub/apps/软件名/版本号`，名字里有 `..`、斜杠、控制字符时返回 `config.invalid_path` |
| `Paths.CertDir(域名)` | `/etc/vps-hub/certs/域名` |
| `Paths.SiteDir(域名)` | `/var/www/域名` |
| `DefaultTimezone` | 默认时区 `Asia/Shanghai` |
| `SettingTimezone` | 设置项键名 `settings.timezone` |
| `ValidateSettingKey(键名)` | 检查键名是否为"模块名.设置名"（小写英文、数字、下划线），不对时返回 `config.invalid_setting_key` |
| `Programs()` | 允许执行的程序登记表（短名 → 绝对路径）的副本 |
| `ProgramPath(短名)` | 按短名查绝对路径 |
| `ProgramNames()` | 已登记的短名列表 |

## 允许执行的程序登记表

| 短名 | 绝对路径 |
|---|---|
| `systemctl` | `/usr/bin/systemctl` |
| `journalctl` | `/usr/bin/journalctl` |
| `sshd` | `/usr/sbin/sshd` |
| `ss` | `/usr/bin/ss` |
| `timedatectl` | `/usr/bin/timedatectl` |

本次只登记 core 自己会用到的程序；业务模块要用的程序，由各模块交付时申请添加。

## 依赖

只依赖 `core/errs`。

## 设置项

| 键名 | 说明 | 默认 |
|---|---|---|
| `settings.timezone` | 面板时区（IANA 名称） | 空，表示 `Asia/Shanghai` |
