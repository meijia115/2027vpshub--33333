package guard

import (
	"context"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

// setRestoreFail 让假防火墙的恢复从下一次起返回 err（nil 表示恢复正常）。
func (f *fakeFirewall) setRestoreFail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

// slowApplySpec 返回一个先把假防火墙改成 x、然后卡住、放行后才晚到地再改成 late 的改动。
func slowApplySpec(t *testing.T, fw *fakeFirewall, late string) (Spec, func()) {
	t.Helper()
	wait, release := block(t)
	s := spec("firewall", fw, "x")
	s.Apply = func(context.Context) error {
		fw.set("x")
		<-wait
		fw.set(late)
		return nil
	}
	return s, release
}

// TestSlowCallbackSecondRestoreFails：Apply 超时后第一次恢复成功，回调结束后的第二次恢复失败：
// 记 failed（原因沿用恢复失败的固定文字）、推送 alert，之后放开类型。
func TestSlowCallbackSecondRestoreFails(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	h.g.applyLimit = shortLimit
	fw := h.register(t, "firewall")
	s, release := slowApplySpec(t, fw, "x late")
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.GuardApplyFailed)
	if fw.restoreCount() != 1 || lastRow(t, h.db, "firewall").status != StatusPending {
		t.Fatalf("第一次恢复应该成功、库里仍是 pending：%d", fw.restoreCount())
	}
	fw.setRestoreFail(errFake)
	release()
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertMessage {
		t.Fatalf("第二次恢复失败应该推送 alert：%+v", e)
	}
	waitFor(t, "放开这个类型", func() bool {
		_, ok := h.g.Active(context.Background(), "firewall")
		return !ok
	})
	if fw.restoreCount() != 2 {
		t.Fatalf("应该恢复两次：%d", fw.restoreCount())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusFailed || r.reason != reasonRestoreError {
		t.Fatalf("第二次恢复失败应该记 failed：%+v", r)
	}
	fw.setRestoreFail(nil)
	h.begin(t, spec("firewall", fw, "z"))
}

// TestSlowCallbackFirstRestoreFails：Apply 超时后第一次恢复就失败：马上返回 guard.restore_failed 并推送 alert，
// 但库里不记最终状态、类型继续占着；回调结束后第二次恢复成功，库里以它为准记 reverted，然后才放开类型。
func TestSlowCallbackFirstRestoreFails(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	h.g.applyLimit = shortLimit
	fw := h.register(t, "firewall")
	s, release := slowApplySpec(t, fw, "x late")
	fw.setRestoreFail(errFake)
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.GuardRestoreFailed)
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertMessage {
		t.Fatalf("第一次恢复失败应该马上推送 alert：%+v", e)
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusPending {
		t.Fatalf("最终状态要等第二次恢复，库里应该还是 pending：%+v", r)
	}
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "y")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("回调还没结束，新的 Begin 应该返回 guard.busy：%v", err)
	}
	fw.setRestoreFail(nil)
	release()
	waitFor(t, "放开这个类型", func() bool {
		_, ok := h.g.Active(context.Background(), "firewall")
		return !ok
	})
	if fw.restoreCount() != 2 || fw.get() != fakeSnapshot {
		t.Fatalf("第二次恢复应该把设置恢复原样：%d %q", fw.restoreCount(), fw.get())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonApplyFailed {
		t.Fatalf("库里应该以第二次恢复为准记 reverted：%+v", r)
	}
	h.begin(t, spec("firewall", fw, "z"))
}
