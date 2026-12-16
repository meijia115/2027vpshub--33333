package host

import (
	"net/http"
	"net/netip"
	"runtime"

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

// Probe 读取一台机器的主机信息。字段都可以在测试里替换：
// 文件路径用 config.ForRoot 指到临时目录，命令用 execx.Fake，网卡地址和 GCP 信息服务也能换成假的，
// 这样测试不碰真实系统、不联网。
type Probe struct {
	Paths       config.Paths                 // 读取 os-release、meminfo、DMI、sshd_config 的路径
	Runner      execx.Runner                 // 执行 sshd、systemctl、ss、timedatectl
	Addrs       func() ([]netip.Addr, error) // 取本机网卡上的全部地址
	MetadataURL string                       // GCP 信息服务查公网 IPv4 的地址
	HTTPClient  *http.Client                 // 访问 GCP 信息服务用的客户端（超时 2 秒、不走代理、不跟随跳转）
}

// New 按路径和执行器创建 Probe，其余字段用真实默认值。
func New(p config.Paths, r execx.Runner) *Probe {
	return &Probe{
		Paths:       p,
		Runner:      r,
		Addrs:       interfaceAddrs,
		MetadataURL: gcpMetadataURL,
		HTTPClient:  newMetadataClient(),
	}
}

// OSInfo 是系统名称和版本。
type OSInfo struct {
	ID         string // 例如 debian、ubuntu
	VersionID  string // 例如 12、24.04
	PrettyName string // 给人看的完整名称，例如 Debian GNU/Linux 12 (bookworm)
	Supported  bool   // 只有 Debian 12 及以上、Ubuntu 24.04 及以上才是 true（宪法第 2 条）
}

// MemInfo 是内存和虚拟内存，单位字节。
type MemInfo struct {
	Total     uint64 // 总内存 MemTotal
	Available uint64 // 可用内存 MemAvailable（不是 MemFree）
	SwapTotal uint64 // 虚拟内存总量
	SwapFree  uint64 // 虚拟内存剩余
}

// DiskInfo 是某个路径所在硬盘的容量，单位字节。
type DiskInfo struct {
	Total     uint64 // 总量
	Available uint64 // 普通用户可用（Bavail，不含只留给 root 的部分）
}

// 公网 IP 的来源。
const (
	SourceInterface   = "interface"    // 本机网卡地址
	SourceGCPMetadata = "gcp_metadata" // GCP 内部信息服务
)

// PublicIPs 是自动查到的公网地址。
type PublicIPs struct {
	IPv4   []string // 公网 IPv4，已排序去重
	IPv6   []string // 全球单播 IPv6，已排序去重
	Source string   // IPv4 的来源：interface 或 gcp_metadata；只有 IPv6 时是 interface；没找到时为空
	Found  bool     // 至少找到一个地址
}

// SSH 端口的来源。
const (
	SSHSourceSSHDT      = "sshd -T"     // sshd -T 输出的实际生效配置
	SSHSourceSSHDConfig = "sshd_config" // sshd -T 失败时读取的配置文件（含 Include）
	SSHSourceSocket     = "ssh.socket"  // 已启用的 ssh.socket 监听
	SSHSourceSS         = "ss"          // ss 查到的 sshd 正在监听的端口
	SSHSourceDefault    = "default"     // 都没取到时的兜底 22
)

// SSHPorts 是当前 SSH 端口。防火墙靠它永远放行 SSH，所以 Ports 至少有一个。
type SSHPorts struct {
	Ports    []int            // 端口，升序去重
	Sources  map[int][]string // 每个端口来自哪几处
	Fallback bool             // 三处都没取到，用了兜底的 22
}

// TimeSync 是时间同步状态。
type TimeSync struct {
	Synchronized bool // 时间已经同步（NTPSynchronized=yes）
	NTPEnabled   bool // 开了自动对时（NTP=yes）
	Known        bool // 查得到；为 false 时前两项没有意义
}

// Info 是全部主机信息的汇总。某一项失败只在对应的 Err 字段里记下统一错误，其他项照常给出，
// 这样 vps status 和概览页总能显示能读到的部分。
type Info struct {
	OS          OSInfo
	OSErr       error
	Arch        string
	Memory      MemInfo
	MemoryErr   error
	Disk        DiskInfo
	DiskErr     error
	Cloud       string
	PublicIPs   PublicIPs
	PublicIPErr error
	SSH         SSHPorts
	SSHErr      error
	TimeSync    TimeSync
	TimeSyncErr error
}

// Arch 返回 CPU 架构，例如 amd64、arm64；下载软件时按它选文件。
func Arch() string {
	return runtime.GOARCH
}
