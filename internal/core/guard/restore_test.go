package guard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

func TestApplyFailedRestores(t *testing.T) {
	for name, apply := range map[string]func(fw *fakeFirewall) func(context.Context) error{
		"error": func(fw *fakeFirewall) func(context.Context) error {
			return func(context.Context) error {
				fw.set("half applied")
				return errFake
			}
		},
		"panic": func(fw *fakeFirewall) func(context.Context) error {
			return func(context.Context) error {
				fw.set("half applied")
				panic("boom")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, openDB(t), baseNow)
			fw := h.register(t, "firewall")
			s := spec("firewall", fw, "")
			s.Apply = apply(fw)
			_, err := h.g.Begin(context.Background(), s)
			if errs.CodeOf(err) != errs.GuardApplyFailed {
				t.Fatalf("应该返回 guard.apply_failed：%v", err)
			}
			if fw.get() != fakeSnapshot {
				t.Fatalf("应用失败后应该恢复原样：%q", fw.get())
			}
			if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonApplyFailed {
				t.Fatalf("库里状态不对：%+v", r)
			}
			if _, ok := h.g.Active(context.Background(), "firewall"); ok {
				t.Fatal("恢复后应该放开这个类型")
			}
			h.begin(t, spec("firewall", fw, "again"))
		})
	}
}

func TestSelfCheckFailedRestores(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "deny all")
	s.SelfCheck = func(context.Context) error { return errFake }
	persisted := false
	s.Persist = func(context.Context) error {
		persisted = true
		return nil
	}
	_, err := h.g.Begin(context.Background(), s)
	if errs.CodeOf(err) != errs.GuardSelfcheckFailed {
		t.Fatalf("应该返回 guard.selfcheck_failed：%v", err)
	}
	if fw.get() != fakeSnapshot || persisted {
		t.Fatal("自检失败应该恢复原样，并且绝不持久化")
	}
	e := h.waitEvent(t, events.TypeGuardReverted)
	if e.Module != "firewall" || e.Reason != reasonSelfcheck {
		t.Fatalf("guard.reverted 内容不对：%+v", e)
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

// TestRestoreFailures 覆盖恢复出错和 panic；恢复卡住超时见 limits_test.go 的 TestRestoreTimeoutKeepsKindBusy。
func TestRestoreFailures(t *testing.T) {
	cases := map[string]struct {
		restore func(context.Context, string) error
		reason  string
	}{
		"error": {func(context.Context, string) error { return errFake }, reasonRestoreError},
		"panic": {func(context.Context, string) error { panic("restore boom") }, reasonRestorePanic},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, openDB(t), baseNow)
			if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: c.restore}); err != nil {
				t.Fatal(err)
			}
			fw := &fakeFirewall{rules: fakeSnapshot}
			p := h.begin(t, spec("firewall", fw, "x"))
			err := h.g.RevertNow(context.Background(), p.Token)
			if errs.CodeOf(err) != errs.GuardRestoreFailed {
				t.Fatalf("应该返回 guard.restore_failed：%v", err)
			}
			if r := lastRow(t, h.db, "firewall"); r.status != StatusFailed || r.reason != c.reason {
				t.Fatalf("库里应该记 failed 和原因：%+v", r)
			}
			if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertMessage {
				t.Fatalf("alert 内容不对：%+v", e)
			}
			if _, ok := h.g.Active(context.Background(), "firewall"); ok {
				t.Fatal("记了 failed 以后应该放开这个类型")
			}
		})
	}
}

func TestTimeoutRestoreFailedAlerts(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	fw.mu.Lock()
	fw.fail = errFake
	fw.mu.Unlock()
	h.clock.advance(30 * time.Second)
	if h.timers.fireAll() != 1 {
		t.Fatal("应该有一个倒计时到点")
	}
	h.waitEvent(t, events.TypeAlert)
	if r := lastRow(t, h.db, "firewall"); r.status != StatusFailed {
		t.Fatalf("到点恢复失败应该记 failed：%+v", r)
	}
	if err := h.g.Confirm(context.Background(), p.Token); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("恢复失败以后令牌也应失效：%v", err)
	}
}

func TestApplyFailedAndRestoreFailed(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	fw.fail = errFake
	s := spec("firewall", fw, "")
	s.Apply = func(context.Context) error { return errFake }
	_, err := h.g.Begin(context.Background(), s)
	if errs.CodeOf(err) != errs.GuardRestoreFailed {
		t.Fatalf("恢复也失败时应该返回更要紧的 guard.restore_failed：%v", err)
	}
	h.waitEvent(t, events.TypeAlert)
}

func TestRestoreIgnoresCallerCancel(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	var restoreCtxErr error
	restored := false
	restore := func(ctx context.Context, _ string) error {
		restoreCtxErr = ctx.Err()
		restored = true
		return nil
	}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: restore}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := Spec{Kind: "firewall", Snapshot: fakeSnapshot, Apply: func(context.Context) error {
		cancel() // 网页在应用途中断开了
		return errFake
	}}
	if _, err := h.g.Begin(ctx, s); errs.CodeOf(err) != errs.GuardApplyFailed {
		t.Fatalf("应该返回 guard.apply_failed：%v", err)
	}
	if !restored || restoreCtxErr != nil {
		t.Fatalf("调用方取消后也必须恢复，恢复用的 ctx 不能是已取消的：%v %v", restored, restoreCtxErr)
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted {
		t.Fatalf("取消后库里也要记下 reverted：%+v", r)
	}
}

func TestDeadlineWriteFailedRestores(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "x")
	s.SelfCheck = func(ctx context.Context) error {
		// 模拟第 5 步写截止时间时找不到记录。
		_, err := h.db.Exec(ctx, `DELETE FROM core_guard WHERE kind = 'firewall'`)
		return err
	}
	_, err := h.g.Begin(context.Background(), s)
	if errs.CodeOf(err) != errs.GuardApplyFailed || fw.get() != fakeSnapshot {
		t.Fatalf("截止时间写不进去应该恢复并返回 guard.apply_failed：%v %q", err, fw.get())
	}
}

func TestSafeCallAndReasons(t *testing.T) {
	err := safeCall(context.Background(), func(context.Context) error { panic("x") })
	var p *panicError
	if !errors.As(err, &p) || p.Error() != "panic: x" {
		t.Fatalf("panic 应该转成错误：%v", err)
	}
	if safeCall(context.Background(), func(context.Context) error { return nil }) != nil {
		t.Fatal("正常返回不应该有错")
	}
	if restoreFailReason(errFake) != reasonRestoreError || restoreFailReason(errTooSlow) != reasonRestoreSlow || restoreFailReason(err) != reasonRestorePanic {
		t.Fatal("恢复失败原因归类不对")
	}
	if redactErr(nil) != "" {
		t.Fatal("没有错误时应为空")
	}
}
