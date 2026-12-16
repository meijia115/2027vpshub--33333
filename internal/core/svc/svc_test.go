package svc

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
	"github.com/meijia115/2027vpshub/internal/core/safefile"
)

// 编译期证明 Manager 满足 safefile.Reloader，safefile 改配置后可以直接用它重载服务。
var _ safefile.Reloader = (*Manager)(nil)

// errFake 是假执行器返回的失败。
var errFake = errors.New("fake failure")

// newTest 创建一个用假执行器、临时目录的 Manager。
func newTest(t *testing.T) (*Manager, *execx.Fake) {
	t.Helper()
	f := &execx.Fake{}
	return New(f, config.ForRoot(t.TempDir())), f
}

// wantCalls 核对假执行器收到的全部命令和参数。
func wantCalls(t *testing.T, f *execx.Fake, want ...execx.Call) {
	t.Helper()
	got := f.Calls()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("命令不对\n得到：%v\n期望：%v", got, want)
	}
}

func call(name string, args ...string) execx.Call {
	return execx.Call{Name: name, Args: args}
}

func TestActions(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		verb string
		fn   func(*Manager) error
	}{
		{"start", func(m *Manager) error { return m.Start(ctx, "xray") }},
		{"stop", func(m *Manager) error { return m.Stop(ctx, "xray.service") }},
		{"restart", func(m *Manager) error { return m.Restart(ctx, "xray") }},
		{"reload-or-restart", func(m *Manager) error { return m.Reload(ctx, "xray") }},
		{"enable", func(m *Manager) error { return m.Enable(ctx, "xray") }},
		{"disable", func(m *Manager) error { return m.Disable(ctx, "xray") }},
	}
	for _, c := range cases {
		t.Run(c.verb, func(t *testing.T) {
			m, f := newTest(t)
			if err := c.fn(m); err != nil {
				t.Fatalf("不应失败：%v", err)
			}
			wantCalls(t, f, call("systemctl", c.verb, "xray.service"))

			f.Set("systemctl", execx.Result{ExitCode: 1}, errs.New(errs.ExecxFailed, "", ""))
			f.Reset()
			err := c.fn(m)
			if !errs.Is(err, errs.SvcActionFailed) {
				t.Fatalf("应返回 svc.action_failed，得到 %v", err)
			}
			if e := (*errs.Error)(nil); !errors.As(err, &e) || e.Fix != actionFix {
				t.Fatalf("Fix 不对：%v", err)
			}
		})
	}
}

func TestActionInvalidName(t *testing.T) {
	m, f := newTest(t)
	ctx := context.Background()
	for _, name := range []string{"", "-x", "--now", ".service", "a/b", "a b", "a;b", "x\n", "名字", strings.Repeat("a", 65)} {
		if err := m.Start(ctx, name); !errs.Is(err, errs.SvcInvalidName) {
			t.Fatalf("%q 应被拒绝，得到 %v", name, err)
		}
	}
	wantCalls(t, f)
}

func TestUnitName(t *testing.T) {
	for in, want := range map[string]string{
		"xray":           "xray.service",
		"xray.service":   "xray.service",
		"getty@tty1":     "getty@tty1.service",
		"a_b-c.d":        "a_b-c.d.service",
		"9openlist":      "9openlist.service",
		"svc.service.ok": "svc.service.ok.service",
	} {
		got, err := unitName(in)
		if err != nil || got != want {
			t.Fatalf("%q：得到 %q, %v，期望 %q", in, got, err, want)
		}
	}
}

func TestDaemonReload(t *testing.T) {
	m, f := newTest(t)
	if err := m.DaemonReload(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f, call("systemctl", "daemon-reload"))
	f.Set("systemctl", execx.Result{}, errFake)
	if err := m.DaemonReload(context.Background()); !errs.Is(err, errs.SvcActionFailed) {
		t.Fatalf("应返回 svc.action_failed，得到 %v", err)
	}
}

func TestDefaults(t *testing.T) {
	m := &Manager{Runner: &execx.Fake{}}
	if m.logger() == nil || m.applier() == nil {
		t.Fatal("零值 Manager 应有默认日志器和 Applier")
	}
}
