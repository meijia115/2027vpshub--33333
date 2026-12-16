package host

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

// failed 模拟 execx 对退出码非 0 返回的错误。
func failed() error {
	return errs.New(errs.ExecxFailed, "", "")
}

// sshFake 按顺序预设 sshd -T、systemctl show ssh.socket、ss 三条命令的输出；输出为 "-" 表示命令失败。
func sshFake(fake *execx.Fake, sshdT, socket, ss string) {
	for name, out := range map[string]string{"sshd": sshdT, "systemctl": socket, "ss": ss} {
		if out == "-" {
			fake.Set(name, execx.Result{ExitCode: 1}, failed())
		} else {
			fake.Set(name, execx.Result{Stdout: out}, nil)
		}
	}
}

// checkPorts 检查端口列表和兜底标记。
func checkPorts(t *testing.T, got SSHPorts, want []int, fallback bool) {
	t.Helper()
	if !slices.Equal(got.Ports, want) || got.Fallback != fallback {
		t.Fatalf("端口不对：得到 %v（兜底 %v），应为 %v（兜底 %v）；来源 %v", got.Ports, got.Fallback, want, fallback, got.Sources)
	}
}

const ssOutput = `LISTEN 0      128          0.0.0.0:2200      0.0.0.0:*    users:(("sshd",pid=812,fd=3))
LISTEN 0      128             [::]:2200         [::]:*    users:(("sshd",pid=812,fd=4))
LISTEN 0      511          0.0.0.0:80        0.0.0.0:*    users:(("nginx",pid=900,fd=6))
LISTEN 0      4096               *:22              *:*    users:(("systemd",pid=1,fd=50))
`

func TestSSHPortsOnlySSHDT(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "port 2222\nport 22\nlistenaddress 0.0.0.0:2222\nlistenaddress [::]:22\npermitrootlogin no\n", "-", "-")
	got, err := p.SSHPorts(context.Background())
	if err != nil {
		t.Fatalf("不应出错：%v", err)
	}
	checkPorts(t, got, []int{22, 2222}, false)
	if !slices.Equal(got.Sources[22], []string{SSHSourceSSHDT}) {
		t.Fatalf("来源不对：%v", got.Sources)
	}
}

func TestSSHPortsOnlySS(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "-", "-", ssOutput)
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{2200}, false)
	if !slices.Equal(got.Sources[2200], []string{SSHSourceSS}) {
		t.Fatalf("来源不对：%v", got.Sources)
	}
}

func TestSSHPortsSocketActive(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "-", "ActiveState=active\nListen=[::]:22 (Stream)\nListen=0.0.0.0:2022 (Stream)\n", "-")
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{22, 2022}, false)
	if !slices.Equal(got.Sources[22], []string{SSHSourceSocket}) {
		t.Fatalf("来源不对：%v", got.Sources)
	}
	calls := fake.Calls()
	want := []string{"show", "ssh.socket", "--property=ActiveState", "--property=Listen"}
	if !slices.ContainsFunc(calls, func(c execx.Call) bool { return c.Name == "systemctl" && slices.Equal(c.Args, want) }) {
		t.Fatalf("systemctl 参数不对：%v", calls)
	}
}

func TestSSHPortsSocketInactiveIgnored(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "port 22\n", "Listen=[::]:2022 (Stream)\nActiveState=inactive\n", "-")
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{22}, false)
}

func TestSSHPortsAllFailFallback(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "-", "-", "-")
	got, err := p.SSHPorts(context.Background())
	if err != nil {
		t.Fatalf("三处都失败也不应返回错误：%v", err)
	}
	checkPorts(t, got, []int{22}, true)
	if !slices.Equal(got.Sources[22], []string{SSHSourceDefault}) {
		t.Fatalf("来源应为兜底：%v", got.Sources)
	}
	p.Runner = nil
	got, _ = p.SSHPorts(context.Background())
	checkPorts(t, got, []int{22}, true)
}

func TestSSHPortsInvalidDropped(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "port 0\nport 70000\nport abc\nport -1\nport +22\nport 2222\n", "ActiveState=active\nListen=[::]:99999 (Stream)\n", "LISTEN 0 128 0.0.0.0:0 0.0.0.0:* users:((\"sshd\",pid=1,fd=3))\n")
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{2222}, false)
}

func TestSSHPortsMergeSortDedup(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "port 2222\nport 22\n", "ActiveState=active\nListen=[::]:22 (Stream)\n", ssOutput+"LISTEN 0 128 0.0.0.0:443 0.0.0.0:* users:((\"sshd\",pid=812,fd=5))\n")
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{22, 443, 2200, 2222}, false)
	if !slices.Equal(got.Sources[22], []string{SSHSourceSSHDT, SSHSourceSocket}) {
		t.Fatalf("22 应同时来自 sshd -T 和 ssh.socket：%v", got.Sources)
	}
}

func TestSSHPortsConfigFallbackWithInclude(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "-", "-", "-")
	dir := filepath.Dir(p.Paths.SSHDConfig)
	writeFile(t, p.Paths.SSHDConfig, "Port 2200 # 注释\n# Port 9999\nInclude /etc/ssh/sshd_config.d/*.conf\nInclude rel.conf\n")
	writeFile(t, filepath.Join(dir, "sshd_config.d", "a.conf"), "Port=2201\nListenAddress [2001:db8::1]:2202\nListenAddress 2001:db8::2\nInclude /etc/ssh/sshd_config\n")
	writeFile(t, filepath.Join(dir, "rel.conf"), "\tport\t2203\r\n")
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{2200, 2201, 2202, 2203}, false)
	if !slices.Equal(got.Sources[2201], []string{SSHSourceSSHDConfig}) {
		t.Fatalf("来源不对：%v", got.Sources)
	}
}

func TestSSHPortsSSHDTEmptyUsesConfig(t *testing.T) {
	p, fake := newTestProbe(t)
	sshFake(fake, "permitrootlogin no\n", "-", "-")
	writeFile(t, p.Paths.SSHDConfig, "Port 2022\nInclude [\n")
	got, _ := p.SSHPorts(context.Background())
	checkPorts(t, got, []int{2022}, false)
}

func TestPortOfAddr(t *testing.T) {
	cases := map[string]int{"0.0.0.0:22": 22, "[::]:22": 22, "*:22": 22, "22": 22, "2001:db8::1": 0, "[::1]": 0, "0.0.0.0": 0, "0.0.0.0%eth0:2222": 2222}
	for in, want := range cases {
		got, ok := portOfAddr(in)
		if (want == 0 && ok) || (want != 0 && got != want) {
			t.Fatalf("%s 得到 %d %v，应为 %d", in, got, ok, want)
		}
	}
}
