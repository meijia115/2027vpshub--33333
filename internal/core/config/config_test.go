package config

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// allPaths 用反射取出 Paths 里除 Root 以外的全部路径，保证新增字段也会被测试覆盖到。
func allPaths(p Paths) map[string]string {
	m := map[string]string{}
	v := reflect.ValueOf(p)
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		if name == "Root" {
			continue
		}
		m[name] = v.Field(i).String()
	}
	return m
}

func TestDefaultMatchesDoc01(t *testing.T) {
	p := Default()
	want := map[string]string{
		"Binary":          "/usr/local/bin/vps-hub",
		"BinaryLink":      "/usr/local/bin/vps",
		"BinDir":          "/usr/local/bin",
		"DataDir":         "/etc/vps-hub",
		"Database":        "/etc/vps-hub/vps-hub.db",
		"MasterKey":       "/etc/vps-hub/master.key",
		"CertsDir":        "/etc/vps-hub/certs",
		"AppsDir":         "/opt/vps-hub/apps",
		"OpenListDataDir": "/opt/vps-hub/data/openlist",
		"XrayConfig":      "/usr/local/etc/xray/config.json",
		"CaddyConfig":     "/etc/caddy/Caddyfile",
		"HysteriaConfig":  "/etc/hysteria/config.yaml",
		"DaeConfig":       "/usr/local/etc/dae/config.dae",
		"DaeGeoIP":        "/usr/local/share/dae/geoip.dat",
		"TeldriveConfig":  "/etc/teldrive/config.toml",
		"RcloneConfig":    "/etc/vps-hub/rclone.conf",
		"Aria2Config":     "/etc/aria2/aria2.conf",
		"WebRoot":         "/var/www",
		"KeepaliveDir":    "/var/lib/vps-hub/keepalive",
		"DownloadTemp":    "/var/tmp/vps-hub",
		"OSRelease":       "/etc/os-release",
		"MemInfo":         "/proc/meminfo",
		"DMIDir":          "/sys/class/dmi/id",
		"SSHDConfig":      "/etc/ssh/sshd_config",
		"SystemdUnitDir":  "/etc/systemd/system",
	}
	got := allPaths(p)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("路径和 01 号第三节不一致：\n得到 %v\n应为 %v", got, want)
	}
	if p.Root != "/" {
		t.Fatalf("真实路径的 Root 应该是 /，实际是 %q", p.Root)
	}
}

func TestForRootPutsEverythingUnderRoot(t *testing.T) {
	root := t.TempDir()
	p := ForRoot(root)
	if p.Root != root {
		t.Fatalf("Root 不对：%q", p.Root)
	}
	def := allPaths(Default())
	for name, got := range allPaths(p) {
		want := filepath.Join(root, filepath.FromSlash(def[name]))
		if got != want {
			t.Fatalf("%s 应为 %q，实际是 %q", name, want, got)
		}
		rel, err := filepath.Rel(root, got)
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("%s 跳出了临时目录：%q", name, got)
		}
	}
}

func TestAppCertSiteDir(t *testing.T) {
	root := t.TempDir()
	p := ForRoot(root)
	d, err := p.AppDir("demo", "v1.2.3")
	if err != nil || d != filepath.Join(p.AppsDir, "demo", "v1.2.3") {
		t.Fatalf("AppDir 结果不对：%q %v", d, err)
	}
	c, err := p.CertDir("example.com")
	if err != nil || c != filepath.Join(p.CertsDir, "example.com") {
		t.Fatalf("CertDir 结果不对：%q %v", c, err)
	}
	s, err := p.SiteDir("example.com")
	if err != nil || s != filepath.Join(p.WebRoot, "example.com") {
		t.Fatalf("SiteDir 结果不对：%q %v", s, err)
	}
}

func TestDirHelpersRejectUnsafeSegments(t *testing.T) {
	p := Default()
	bad := []string{"", ".", "..", "../etc", "a/b", `a\b`, "a\x00b", "a\nb"}
	for _, s := range bad {
		if _, err := p.AppDir(s, "v1"); !errs.Is(err, errs.ConfigInvalidPath) {
			t.Fatalf("AppDir 软件名 %q 应该被拒绝，实际：%v", s, err)
		}
		if _, err := p.AppDir("demo", s); !errs.Is(err, errs.ConfigInvalidPath) {
			t.Fatalf("AppDir 版本号 %q 应该被拒绝，实际：%v", s, err)
		}
		if _, err := p.CertDir(s); !errs.Is(err, errs.ConfigInvalidPath) {
			t.Fatalf("CertDir %q 应该被拒绝，实际：%v", s, err)
		}
		if _, err := p.SiteDir(s); !errs.Is(err, errs.ConfigInvalidPath) {
			t.Fatalf("SiteDir %q 应该被拒绝，实际：%v", s, err)
		}
	}
}

func TestValidateSettingKey(t *testing.T) {
	good := []string{SettingTimezone, "traffic.limit_gb", "a.b", "m2.x_1"}
	for _, k := range good {
		if err := ValidateSettingKey(k); err != nil {
			t.Fatalf("%q 应该是合法键名：%v", k, err)
		}
	}
	bad := []string{"", "timezone", "Settings.timezone", "settings.Timezone", "settings.", ".x", "a.b.c", "a.1b", "a b.c", "设置.时区", strings.Repeat("a", 130) + ".b"}
	for _, k := range bad {
		err := ValidateSettingKey(k)
		if !errs.Is(err, errs.ConfigInvalidSettingKey) {
			t.Fatalf("%q 应该被拒绝，实际：%v", k, err)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("短", 4); got != "短" {
		t.Fatalf("短内容不应截断：%q", got)
	}
	if got := truncate("一二三四五六", 3); got != "一二三……" {
		t.Fatalf("应该按字符截断：%q", got)
	}
}

func TestPrograms(t *testing.T) {
	m := Programs()
	if m["systemctl"] != "/usr/bin/systemctl" || m["journalctl"] != "/usr/bin/journalctl" {
		t.Fatalf("登记表内容不对：%v", m)
	}
	m["systemctl"] = "/tmp/evil"
	if p, _ := ProgramPath("systemctl"); p != "/usr/bin/systemctl" {
		t.Fatal("改动副本影响到了登记表本身")
	}
	if _, ok := ProgramPath("sh"); ok {
		t.Fatal("没有登记的程序不应该查得到")
	}
	names := ProgramNames()
	if !reflect.DeepEqual(names, []string{"journalctl", "ss", "sshd", "systemctl", "timedatectl"}) {
		t.Fatalf("ProgramNames 结果不对：%v", names)
	}
	for _, n := range names {
		p, _ := ProgramPath(n)
		if !strings.HasPrefix(p, "/") {
			t.Fatalf("登记的 %s 不是绝对路径：%q", n, p)
		}
	}
}

func TestDefaultTimezone(t *testing.T) {
	if DefaultTimezone != "Asia/Shanghai" {
		t.Fatalf("默认时区应为 Asia/Shanghai：%q", DefaultTimezone)
	}
	if err := ValidateSettingKey(SettingTimezone); err != nil {
		t.Fatal(err)
	}
}
