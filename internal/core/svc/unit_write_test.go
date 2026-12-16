package svc

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
	"github.com/meijia115/2027vpshub/internal/core/safefile"
)

// newUnitTest 创建 Manager 并建好服务文件目录；systemctl 的 show 返回 load 作为 LoadState，
// 动词在 fail 里的返回失败。
func newUnitTest(t *testing.T, load string, fail ...string) (*Manager, *execx.Fake) {
	t.Helper()
	m, f := newTest(t)
	m.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := os.MkdirAll(m.Paths.SystemdUnitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.SetFunc("systemctl", func(_ context.Context, args []string) (execx.Result, error) {
		for _, v := range fail {
			if args[0] == v {
				return execx.Result{ExitCode: 1}, errFake
			}
		}
		if args[0] == "show" {
			return execx.Result{Stdout: "LoadState=" + load + "\nActiveState=inactive\n"}, nil
		}
		return execx.Result{}, nil
	})
	return m, f
}

var (
	callReload   = call("systemctl", "daemon-reload")
	callShowLoad = call("systemctl", "show", "xray.service", "--no-pager", "--property=LoadState")
)

func TestWriteUnit(t *testing.T) {
	m, f := newUnitTest(t, "loaded")
	if err := m.WriteUnit(context.Background(), xraySpec()); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f, callReload, callShowLoad)
	p := filepath.Join(m.Paths.SystemdUnitDir, "xray.service")
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(golden(t, "xray.service")) {
		t.Fatalf("写入内容不对：\n%s", got)
	}
}

func TestWriteUnitInvalid(t *testing.T) {
	m, f := newUnitTest(t, "loaded")
	u := xraySpec()
	u.Description = "x\n[Service]"
	if err := m.WriteUnit(context.Background(), u); !errs.Is(err, errs.SvcInvalidUnit) {
		t.Fatalf("应返回 svc.invalid_unit，得到 %v", err)
	}
	wantCalls(t, f)
	if _, err := os.Stat(filepath.Join(m.Paths.SystemdUnitDir, "xray.service")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("不应写出文件：%v", err)
	}
}

func TestWriteUnitNotLoadedRollsBack(t *testing.T) {
	m, f := newUnitTest(t, "bad-setting")
	p := filepath.Join(m.Paths.SystemdUnitDir, "xray.service")
	if err := os.WriteFile(p, []byte("FAKE_OLD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := m.WriteUnit(context.Background(), xraySpec())
	if !errs.Is(err, errs.SafefileVerifyFailed) || !errs.Is(err, errs.SvcInvalidUnit) {
		t.Fatalf("应返回 safefile.verify_failed（原因 svc.invalid_unit），得到 %v", err)
	}
	// Verify 里 daemon-reload + show，失败后 WriteUnit 再 daemon-reload 一次，让 systemd 读到换回的旧文件。
	wantCalls(t, f, callReload, callShowLoad, callReload)
	got, rerr := os.ReadFile(p)
	if rerr != nil || string(got) != "FAKE_OLD\n" {
		t.Fatalf("应换回旧文件：%q %v", got, rerr)
	}
}

func TestWriteUnitReloadFails(t *testing.T) {
	m, f := newUnitTest(t, "loaded", "daemon-reload")
	err := m.WriteUnit(context.Background(), xraySpec())
	if !errs.Is(err, errs.SafefileVerifyFailed) || !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("应返回 safefile.verify_failed，得到 %v", err)
	}
	wantCalls(t, f, callReload, callReload)
	if _, err := os.Stat(filepath.Join(m.Paths.SystemdUnitDir, "xray.service")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("原来没有文件，失败后应删掉新文件：%v", err)
	}
}

func TestWriteUnitShowFails(t *testing.T) {
	m, _ := newUnitTest(t, "loaded", "show")
	if err := m.WriteUnit(context.Background(), xraySpec()); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("应返回 svc.action_failed，得到 %v", err)
	}
}

func TestWriteUnitNoDir(t *testing.T) {
	m, _ := newTest(t)
	m.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := m.WriteUnit(context.Background(), xraySpec()); !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("目录不存在应返回 safefile.write_failed，得到 %v", err)
	}
}

// writeUnitFiles 在服务文件目录里放好服务文件和 safefile 的备份，返回两者路径。
func writeUnitFiles(t *testing.T, m *Manager) (string, string) {
	t.Helper()
	p := filepath.Join(m.Paths.SystemdUnitDir, "xray.service")
	bak := p + safefile.BackupSuffix
	for _, f := range []string{p, bak} {
		if err := os.WriteFile(f, []byte("FAKE_UNIT\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p, bak
}

func TestRemoveUnit(t *testing.T) {
	m, f := newUnitTest(t, "loaded")
	p, bak := writeUnitFiles(t, m)
	if err := m.RemoveUnit(context.Background(), "xray"); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f,
		call("systemctl", "show", "xray.service", "--no-pager", "--property=LoadState", "--property=ActiveState",
			"--property=SubState", "--property=UnitFileState", "--property=MainPID"),
		call("systemctl", "stop", "xray.service"),
		call("systemctl", "disable", "xray.service"),
		callReload,
	)
	for _, x := range []string{p, bak} {
		if _, err := os.Stat(x); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s 应已删除：%v", x, err)
		}
	}
}

func TestRemoveUnitNotInstalled(t *testing.T) {
	m, f := newUnitTest(t, "not-found")
	if err := m.RemoveUnit(context.Background(), "xray"); err != nil {
		t.Fatal(err)
	}
	// 系统里没有这个服务：跳过停止、取消自启，只清理文件并 daemon-reload，方便卸载失败后重试。
	calls := f.Calls()
	if len(calls) != 2 || calls[0].Args[0] != "show" || calls[1].Args[0] != "daemon-reload" {
		t.Fatalf("命令不对：%v", calls)
	}
}

func TestRemoveUnitErrors(t *testing.T) {
	ctx := context.Background()
	for _, verb := range []string{"show", "stop", "disable", "daemon-reload"} {
		m, _ := newUnitTest(t, "loaded", verb)
		p, _ := writeUnitFiles(t, m)
		if err := m.RemoveUnit(ctx, "xray"); !errs.Is(err, errs.SvcActionFailed) {
			t.Fatalf("%s 失败应返回 svc.action_failed，得到 %v", verb, err)
		}
		if _, err := os.Stat(p); verb != "daemon-reload" && err != nil {
			t.Fatalf("%s 失败时不应删除服务文件：%v", verb, err)
		}
	}
	m, _ := newUnitTest(t, "loaded")
	if err := m.RemoveUnit(ctx, "-x"); !errs.Is(err, errs.SvcInvalidName) {
		t.Fatalf("应返回 svc.invalid_name，得到 %v", err)
	}
}

func TestRemoveUnitDeleteFails(t *testing.T) {
	ctx := context.Background()
	m, _ := newUnitTest(t, "not-found")
	p := filepath.Join(m.Paths.SystemdUnitDir, "xray.service")
	// 用非空目录占住服务文件的位置，删除一定失败（各系统都一样，不需要 root）。
	if err := os.MkdirAll(filepath.Join(p, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveUnit(ctx, "xray"); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("删除失败应返回 svc.action_failed，得到 %v", err)
	}

	// 备份删不掉只写日志，不影响卸载结果。
	m2, _ := newUnitTest(t, "not-found")
	bak := filepath.Join(m2.Paths.SystemdUnitDir, "xray.service"+safefile.BackupSuffix)
	if err := os.MkdirAll(filepath.Join(bak, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m2.RemoveUnit(ctx, "xray"); err != nil {
		t.Fatalf("备份删不掉不应算失败：%v", err)
	}
}
