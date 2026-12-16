package config

import (
	"path/filepath"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// Paths 是面板在目标机器上用到的全部路径（01 号第三节）。
// 路径只在这里定义，其他包一律从这里取，不许自己写死（需求 F1-01）。
// 这里列出的软件配置路径只是纯数据常量，core 里不包含依赖这些软件的逻辑。
type Paths struct {
	Root string // 所有路径的前缀：真实机器上是 "/"，测试时是临时目录

	Binary     string // 面板程序 /usr/local/bin/vps-hub
	BinaryLink string // 短命令 /usr/local/bin/vps，指向面板程序
	BinDir     string // 各软件当前版本的指向所在目录 /usr/local/bin

	DataDir   string // 面板数据目录 /etc/vps-hub（只有 root 能读）
	Database  string // 面板数据库 /etc/vps-hub/vps-hub.db
	MasterKey string // 加密用主密钥 /etc/vps-hub/master.key
	CertsDir  string // 证书目录 /etc/vps-hub/certs，每个域名一个子目录

	AppsDir         string // 各软件程序 /opt/vps-hub/apps，每个软件、每个版本一个子目录
	OpenListDataDir string // OpenList 数据 /opt/vps-hub/data/openlist

	XrayConfig     string // /usr/local/etc/xray/config.json
	CaddyConfig    string // /etc/caddy/Caddyfile
	HysteriaConfig string // /etc/hysteria/config.yaml
	DaeConfig      string // /usr/local/etc/dae/config.dae
	DaeGeoIP       string // /usr/local/share/dae/geoip.dat
	TeldriveConfig string // /etc/teldrive/config.toml
	RcloneConfig   string // /etc/vps-hub/rclone.conf
	Aria2Config    string // /etc/aria2/aria2.conf

	WebRoot      string // 网站文件 /var/www，每个域名一个子目录
	KeepaliveDir string // 保活浏览器资料、截图 /var/lib/vps-hub/keepalive
	DownloadTemp string // 下载临时文件 /var/tmp/vps-hub（放硬盘不放内存）

	OSRelease      string // 系统名称和版本 /etc/os-release（core/host 读取）
	MemInfo        string // 内存和虚拟内存 /proc/meminfo（core/host 读取）
	DMIDir         string // 硬件信息目录 /sys/class/dmi/id（core/host 识别云厂商）
	SSHDConfig     string // SSH 配置 /etc/ssh/sshd_config（core/host 在 sshd -T 取不到时兜底读取，只读不写）
	SystemdUnitDir string // 系统服务文件目录 /etc/systemd/system（core/svc 写服务文件）
}

// Default 返回真实机器上的路径。
func Default() Paths {
	return build("/", func(p string) string { return p })
}

// ForRoot 返回同样结构的路径，但全部放在 root 目录之下，给测试用：测试只碰临时目录，不碰系统目录。
func ForRoot(root string) Paths {
	return build(root, func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) })
}

// build 按 01 号第三节逐项拼出路径；at 决定前缀怎么加。
func build(root string, at func(string) string) Paths {
	return Paths{
		Root: root,

		Binary:     at("/usr/local/bin/vps-hub"),
		BinaryLink: at("/usr/local/bin/vps"),
		BinDir:     at("/usr/local/bin"),

		DataDir:   at("/etc/vps-hub"),
		Database:  at("/etc/vps-hub/vps-hub.db"),
		MasterKey: at("/etc/vps-hub/master.key"),
		CertsDir:  at("/etc/vps-hub/certs"),

		AppsDir:         at("/opt/vps-hub/apps"),
		OpenListDataDir: at("/opt/vps-hub/data/openlist"),

		XrayConfig:     at("/usr/local/etc/xray/config.json"),
		CaddyConfig:    at("/etc/caddy/Caddyfile"),
		HysteriaConfig: at("/etc/hysteria/config.yaml"),
		DaeConfig:      at("/usr/local/etc/dae/config.dae"),
		DaeGeoIP:       at("/usr/local/share/dae/geoip.dat"),
		TeldriveConfig: at("/etc/teldrive/config.toml"),
		RcloneConfig:   at("/etc/vps-hub/rclone.conf"),
		Aria2Config:    at("/etc/aria2/aria2.conf"),

		WebRoot:      at("/var/www"),
		KeepaliveDir: at("/var/lib/vps-hub/keepalive"),
		DownloadTemp: at("/var/tmp/vps-hub"),

		OSRelease:      at("/etc/os-release"),
		MemInfo:        at("/proc/meminfo"),
		DMIDir:         at("/sys/class/dmi/id"),
		SSHDConfig:     at("/etc/ssh/sshd_config"),
		SystemdUnitDir: at("/etc/systemd/system"),
	}
}

// AppDir 返回某个软件某个版本的程序目录 /opt/vps-hub/apps/软件名/版本号/。
// 每个版本一个目录、旧版本保留，升级失败才能换回（宪法第 16 条）。
func (p Paths) AppDir(name, version string) (string, error) {
	if err := checkSegment("软件名", name); err != nil {
		return "", err
	}
	if err := checkSegment("版本号", version); err != nil {
		return "", err
	}
	return filepath.Join(p.AppsDir, name, version), nil
}

// CertDir 返回某个域名的证书目录 /etc/vps-hub/certs/域名/。
func (p Paths) CertDir(domain string) (string, error) {
	if err := checkSegment("域名", domain); err != nil {
		return "", err
	}
	return filepath.Join(p.CertsDir, domain), nil
}

// SiteDir 返回某个域名的网站目录 /var/www/域名/；网站文件只允许放在 /var/www/ 下（01 号第三节）。
func (p Paths) SiteDir(domain string) (string, error) {
	if err := checkSegment("域名", domain); err != nil {
		return "", err
	}
	return filepath.Join(p.WebRoot, domain), nil
}

// checkSegment 检查一段路径名：不能为空、不能是 . 或 ..、不能带斜杠或反斜杠、不能带控制字符，
// 防止拼出跳出允许目录的路径（03 号第三节第 2 条）。
func checkSegment(label, s string) error {
	bad := s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\`) || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
	if bad {
		return errs.New(errs.ConfigInvalidPath, label+"不能为空，也不能带斜杠、.. 或控制字符", "").WithDetail(label + "：" + s)
	}
	return nil
}
