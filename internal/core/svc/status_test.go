package svc

import (
	"context"
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

func showOut(load, active, sub, file, pid string) execx.Result {
	return execx.Result{Stdout: "LoadState=" + load + "\nActiveState=" + active + "\nSubState=" + sub +
		"\nUnitFileState=" + file + "\nMainPID=" + pid + "\n"}
}

func TestStatusArgs(t *testing.T) {
	m, f := newTest(t)
	f.Set("systemctl", showOut("loaded", "active", "running", "enabled", "1234"), nil)
	st, err := m.Status(context.Background(), "xray")
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f, call("systemctl", "show", "xray.service", "--no-pager",
		"--property=LoadState", "--property=ActiveState", "--property=SubState",
		"--property=UnitFileState", "--property=MainPID"))
	want := Status{Name: "xray.service", Exists: true, LoadState: "loaded", ActiveState: "active", SubState: "running",
		UnitFileState: "enabled", Enabled: true, MainPID: 1234, Summary: "运行中"}
	if st != want {
		t.Fatalf("状态不对：%+v", st)
	}
}

func TestStatusSummary(t *testing.T) {
	cases := []struct {
		res     execx.Result
		exists  bool
		enabled bool
		summary string
	}{
		{showOut("not-found", "inactive", "dead", "", "0"), false, false, "没有安装"},
		{showOut("masked", "inactive", "dead", "masked", "0"), true, false, "已被禁止启动"},
		{showOut("bad-setting", "inactive", "dead", "disabled", "0"), true, false, "服务文件有问题"},
		{showOut("loaded", "inactive", "dead", "disabled", "0"), true, false, "已停止"},
		{showOut("loaded", "failed", "failed", "enabled", "0"), true, true, "启动失败"},
		{showOut("loaded", "activating", "start", "enabled-runtime", "0"), true, true, "正在启动"},
		{showOut("loaded", "deactivating", "stop", "static", "9"), true, false, "正在停止"},
		{showOut("loaded", "reloading", "reload", "enabled", "9"), true, true, "正在重载"},
		{showOut("loaded", "maintenance", "x", "enabled", "9"), true, true, "状态未知"},
		{execx.Result{Stdout: "LoadState=loaded\r\nActiveState=active\r\nMainPID=\r\n"}, true, false, "运行中"},
	}
	for _, c := range cases {
		m, f := newTest(t)
		f.Set("systemctl", c.res, nil)
		st, err := m.Status(context.Background(), "demo")
		if err != nil {
			t.Fatal(err)
		}
		if st.Exists != c.exists || st.Enabled != c.enabled || st.Summary != c.summary {
			t.Fatalf("%q：得到 %+v", c.res.Stdout, st)
		}
	}
}

func TestStatusErrors(t *testing.T) {
	ctx := context.Background()
	m, f := newTest(t)
	if _, err := m.Status(ctx, "-bad"); !errs.Is(err, errs.SvcInvalidName) {
		t.Fatalf("应返回 svc.invalid_name，得到 %v", err)
	}
	f.Set("systemctl", execx.Result{ExitCode: 1}, errFake)
	if _, err := m.Status(ctx, "xray"); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("命令失败应返回 svc.action_failed，得到 %v", err)
	}
	f.Set("systemctl", execx.Result{Stdout: "ActiveState=active\n"}, nil)
	if _, err := m.Status(ctx, "xray"); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("缺 LoadState 应返回 svc.action_failed，得到 %v", err)
	}
	f.Set("systemctl", showOut("loaded", "active", "running", "enabled", "abc"), nil)
	if _, err := m.Status(ctx, "xray"); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("MainPID 不是数字应返回 svc.action_failed，得到 %v", err)
	}
}

func TestLogs(t *testing.T) {
	ctx := context.Background()
	m, f := newTest(t)
	f.Set("journalctl", execx.Result{Stdout: "2026-12-15T08:00:00+0000 a\r\n\n2026-12-15T08:00:01+0000 b\n"}, nil)
	got, err := m.Logs(ctx, "xray", 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "2026-12-15T08:00:00+0000 a|2026-12-15T08:00:01+0000 b" {
		t.Fatalf("日志不对：%q", got)
	}
	wantCalls(t, f, call("journalctl", "--unit=xray.service", "--lines=100", "--no-pager", "--output=short-iso", "--quiet"))

	f.Set("journalctl", execx.Result{}, nil)
	got, err = m.Logs(ctx, "xray", 20)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("没有日志应返回空列表：%q %v", got, err)
	}
}

func TestLogsClamp(t *testing.T) {
	for in, want := range map[int]int{0: 100, -5: 1, 1: 1, 500: 500, 501: 500, 99999: 500} {
		if got := clampLines(in); got != want {
			t.Fatalf("clampLines(%d) = %d，期望 %d", in, got, want)
		}
	}
}

func TestLogsErrors(t *testing.T) {
	ctx := context.Background()
	m, f := newTest(t)
	if _, err := m.Logs(ctx, "a b", 10); !errs.Is(err, errs.SvcInvalidName) {
		t.Fatalf("应返回 svc.invalid_name，得到 %v", err)
	}
	f.Set("journalctl", execx.Result{ExitCode: 1}, errFake)
	if _, err := m.Logs(ctx, "xray", 10); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("应返回 svc.action_failed，得到 %v", err)
	}
}
