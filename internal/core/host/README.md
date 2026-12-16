# host：读取主机信息（F1-13）

## 做什么

只读不写地读取这台机器的基本信息，给 `vps status`、概览页、安装前检查和防火墙用：
系统名称和版本、CPU 架构、内存和虚拟内存、硬盘容量、云厂商（能识别 GCP）、公网 IPv4/IPv6、当前 SSH 端口、时间是否已同步。

## 对外函数

| 函数 | 说明 |
|---|---|
| `New(p config.Paths, r execx.Runner) *Probe` | 创建读取器；网卡地址、GCP 信息服务地址和客户端用真实默认值，测试时可以换掉 |
| `(*Probe).OS(ctx) (OSInfo, error)` | 读 os-release：ID、VERSION_ID、PRETTY_NAME；只有 Debian 12+、Ubuntu 24.04+ 算支持（版本按数字比较） |
| `Arch() string` | CPU 架构（amd64 / arm64） |
| `(*Probe).Memory(ctx) (MemInfo, error)` | 读 meminfo：总内存、可用内存（MemAvailable）、虚拟内存总量和剩余，单位字节；缺 MemAvailable 算失败 |
| `DiskFree(path) (DiskInfo, error)` | path 所在硬盘的总量和普通用户可用量（Bavail），单位字节；Linux、macOS 以外返回 `host.unsupported` |
| `(*Probe).Cloud(ctx) string` | 只看本机 DMI 信息：`gcp` 或 `other`，不联网 |
| `(*Probe).PublicIPs(ctx) (PublicIPs, error)` | 先看网卡；没有公网 IPv4 且在 GCP 上时问 GCP 内部信息服务；都没有时返回 `host.public_ip_unknown` |
| `(*Probe).SSHPorts(ctx) (SSHPorts, error)` | sshd -T（失败时读 sshd_config 和 Include）、已启用的 ssh.socket、ss 里 sshd 的监听端口，三处取并集；都没有时返回 [22] 并标记兜底，永不返回错误 |
| `(*Probe).TimeSync(ctx) (TimeSync, error)` | timedatectl：是否已同步、是否开了自动对时；查不到时 Known=false 并返回 `host.read_failed` |
| `(*Probe).Snapshot(ctx) Info` | 汇总以上全部；某一项失败只记在该项的 Err 字段，整体不失败 |

## 依赖谁

- `config`：所有文件路径（`OSRelease`、`MemInfo`、`DMIDir`、`SSHDConfig`、`Root`）和程序登记表（`sshd`、`systemctl`、`ss`、`timedatectl`）。
- `errs`：`host.read_failed`、`host.unsupported`、`host.public_ip_unknown`。
- `execx`：只用 `Runner` 接口执行命令，测试用 `execx.Fake`。
- 不新增第三方依赖；硬盘容量用标准库 `syscall.Statfs`。

## 设置项

没有设置项。手动填写的公网 IP 由以后的 settings 模块保存并优先使用，host 不读业务设置。

## 为什么这样做

- **SSH 端口宁可多不能少**：防火墙靠它永远放行 SSH，少一个就可能把用户锁在外面。ssh.socket 只在 active 时才算，因为 Debian 12 上它通常没启用。
- **GCP 信息服务用 http 是例外**：它是本机链路地址 169.254.169.254，只提供 http、不出公网。客户端自建：超时 2 秒、不走代理、不跟随跳转；回应头必须是 `Metadata-Flavor: Google`，最多读 64 字节，内容必须是公网 IPv4，否则当作没查到。
- **文档保留地址不排除**：192.0.2.0/24、198.51.100.0/24、203.0.113.0/24、2001:db8::/32 在真实网卡上不会出现，测试只许用它们当公网地址，所以判断公网时不排除。
