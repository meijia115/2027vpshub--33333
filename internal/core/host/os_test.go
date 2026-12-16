package host

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

// newTestProbe 生成一个只碰临时目录、不执行命令、不联网的 Probe。
func newTestProbe(t *testing.T) (*Probe, *execx.Fake) {
	t.Helper()
	fake := &execx.Fake{}
	p := New(config.ForRoot(t.TempDir()), fake)
	p.Addrs = func() ([]netip.Addr, error) { return nil, nil }
	p.MetadataURL = ""
	return p, fake
}

// writeFile 在临时目录里放一个假文件，目录不存在时先建好。
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOS(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		id        string
		version   string
		supported bool
	}{
		{"debian12", "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\nVERSION_ID=\"12\"\n", "debian", "12", true},
		{"debian11", "ID=debian\nVERSION_ID=\"11\"\n", "debian", "11", false},
		{"debian13", "ID=debian\nVERSION_ID=\"13\"\n", "debian", "13", true},
		{"ubuntu2404", "ID=ubuntu\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\n", "ubuntu", "24.04", true},
		{"ubuntu2210", "ID=ubuntu\nVERSION_ID=\"22.10\"\n", "ubuntu", "22.10", false},
		{"ubuntu2410", "ID=ubuntu\nVERSION_ID=24.10\n", "ubuntu", "24.10", true},
		{"ubuntu9", "ID=ubuntu\nVERSION_ID=\"9.99\"\n", "ubuntu", "9.99", false},
		{"centos", "ID=centos\nVERSION_ID=\"9\"\n", "centos", "9", false},
		{"noversion", "ID=debian\n", "debian", "", false},
		{"badversion", "# 注释\nID='debian'\nVERSION_ID=\"12a\"\nBROKEN\n", "debian", "12a", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := newTestProbe(t)
			writeFile(t, p.Paths.OSRelease, c.content)
			got, err := p.OS(context.Background())
			if err != nil {
				t.Fatalf("不应出错：%v", err)
			}
			if got.ID != c.id || got.VersionID != c.version || got.Supported != c.supported {
				t.Fatalf("结果不对：%+v", got)
			}
		})
	}
}

func TestOSPrettyNameEscape(t *testing.T) {
	p, _ := newTestProbe(t)
	writeFile(t, p.Paths.OSRelease, "ID=debian\nVERSION_ID=12\nPRETTY_NAME=\"Debian \\\"test\\\"\"\n")
	got, err := p.OS(context.Background())
	if err != nil || got.PrettyName != `Debian "test"` {
		t.Fatalf("引号没处理对：%q %v", got.PrettyName, err)
	}
}

func TestOSErrors(t *testing.T) {
	p, _ := newTestProbe(t)
	if _, err := p.OS(context.Background()); !errs.Is(err, errs.HostReadFailed) {
		t.Fatalf("文件不存在应返回 host.read_failed：%v", err)
	}
	writeFile(t, p.Paths.OSRelease, "VERSION_ID=12\n")
	if _, err := p.OS(context.Background()); !errs.Is(err, errs.HostReadFailed) {
		t.Fatalf("缺 ID 应返回 host.read_failed：%v", err)
	}
}

func TestCompareVersion(t *testing.T) {
	if compareVersion([]int{12}, []int{12, 0}) != 0 || compareVersion([]int{9}, []int{12}) != -1 || compareVersion([]int{24, 10}, []int{24, 4}) != 1 {
		t.Fatal("版本比较不对")
	}
	if _, ok := parseVersion("12..1"); ok {
		t.Fatal("空段应算不认识")
	}
}

func TestArch(t *testing.T) {
	if Arch() == "" {
		t.Fatal("架构不应为空")
	}
}
