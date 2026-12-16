package host

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

func TestTimeSync(t *testing.T) {
	cases := []struct {
		out          string
		synchronized bool
		ntp          bool
	}{
		{"NTPSynchronized=yes\nNTP=yes\n", true, true},
		{"NTP=no\nNTPSynchronized=no\n", false, false},
		{"NTPSynchronized=no\nNTP=yes\nOther=1\nbroken\n", false, true},
	}
	for _, c := range cases {
		p, fake := newTestProbe(t)
		fake.Set("timedatectl", execx.Result{Stdout: c.out}, nil)
		got, err := p.TimeSync(context.Background())
		if err != nil || !got.Known || got.Synchronized != c.synchronized || got.NTPEnabled != c.ntp {
			t.Fatalf("结果不对：%q → %+v %v", c.out, got, err)
		}
	}
}

func TestTimeSyncErrors(t *testing.T) {
	p, fake := newTestProbe(t)
	fake.Set("timedatectl", execx.Result{ExitCode: 1}, failed())
	got, err := p.TimeSync(context.Background())
	if !errs.Is(err, errs.HostReadFailed) || got.Known {
		t.Fatalf("命令失败应标记查不到：%+v %v", got, err)
	}
	fake.Set("timedatectl", execx.Result{Stdout: "NTPSynchronized=maybe\nNTP=yes\n"}, nil)
	if got, err := p.TimeSync(context.Background()); !errs.Is(err, errs.HostReadFailed) || got.Known {
		t.Fatalf("输出看不懂应标记查不到：%+v %v", got, err)
	}
	p.Runner = nil
	if got, err := p.TimeSync(context.Background()); !errs.Is(err, errs.HostReadFailed) || got.Known {
		t.Fatalf("没有执行器应标记查不到：%+v %v", got, err)
	}
}

func TestSnapshot(t *testing.T) {
	p, fake := newTestProbe(t)
	writeFile(t, p.Paths.OSRelease, "ID=debian\nVERSION_ID=\"12\"\n")
	writeFile(t, p.Paths.MemInfo, "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	writeFile(t, filepath.Join(p.Paths.DMIDir, "sys_vendor"), "Google\n")
	p.Addrs = addrs("203.0.113.7")
	fake.Set("sshd", execx.Result{Stdout: "port 2222\n"}, nil)
	fake.Set("timedatectl", execx.Result{Stdout: "NTPSynchronized=yes\nNTP=yes\n"}, nil)
	info := p.Snapshot(context.Background())
	if info.OSErr != nil || !info.OS.Supported || info.MemoryErr != nil || info.Memory.Total != 1024000 {
		t.Fatalf("系统或内存不对：%+v", info)
	}
	if info.Cloud != CloudGCP || info.PublicIPErr != nil || info.PublicIPs.IPv4[0] != "203.0.113.7" {
		t.Fatalf("云厂商或公网 IP 不对：%+v", info)
	}
	if info.SSHErr != nil || info.SSH.Ports[0] != 2222 || info.TimeSyncErr != nil || !info.TimeSync.Synchronized {
		t.Fatalf("SSH 或时间同步不对：%+v", info)
	}
	if info.Arch != runtime.GOARCH {
		t.Fatalf("架构不对：%s", info.Arch)
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if info.DiskErr != nil {
			t.Fatalf("硬盘不应出错：%v", info.DiskErr)
		}
	} else if !errs.Is(info.DiskErr, errs.HostUnsupported) {
		t.Fatalf("这个系统上硬盘应记为不支持：%v", info.DiskErr)
	}
}

func TestSnapshotPartialFailure(t *testing.T) {
	// 什么假文件都不放、命令全失败：各项记下自己的错误，SSH 端口仍有兜底 22，整体不失败。
	p, fake := newTestProbe(t)
	sshFake(fake, "-", "-", "-")
	fake.Set("timedatectl", execx.Result{ExitCode: 1}, failed())
	info := p.Snapshot(context.Background())
	if !errs.Is(info.OSErr, errs.HostReadFailed) || !errs.Is(info.MemoryErr, errs.HostReadFailed) {
		t.Fatalf("系统和内存应记下读取失败：%+v", info)
	}
	if !errs.Is(info.PublicIPErr, errs.HostPublicIPUnknown) || info.Cloud != CloudOther {
		t.Fatalf("公网 IP 应记下没找到：%+v", info)
	}
	if info.SSHErr != nil || !info.SSH.Fallback || info.SSH.Ports[0] != 22 {
		t.Fatalf("SSH 应兜底 22：%+v", info.SSH)
	}
	if !errs.Is(info.TimeSyncErr, errs.HostReadFailed) || info.TimeSync.Known {
		t.Fatalf("时间同步应记下查不到：%+v", info.TimeSync)
	}
}
