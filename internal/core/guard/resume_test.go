package guard

import (
	"context"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

// restart 模拟面板重启：在同一个数据库上新建一个 Guard，登记同一个类型（新的假防火墙沿用旧的内容），再调用 Resume。
func restart(t *testing.T, old *harness, oldFW *fakeFirewall, now time.Time, kind string) (*harness, *fakeFirewall) {
	t.Helper()
	h := newHarness(t, old.db, now)
	fw := &fakeFirewall{rules: oldFW.get()}
	if kind != "" {
		if err := h.g.RegisterKind(Kind{Name: kind, Restore: fw.restore}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatalf("Resume 应该成功：%v", err)
	}
	return h, fw
}

func TestResumeContinuesCountdown(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	p := old.begin(t, spec("firewall", oldFW, "changed"))
	h, fw := restart(t, old, oldFW, baseNow.Add(10*time.Second+500*time.Millisecond), "firewall")
	if d, _ := h.timers.last(t); d != 19*time.Second+500*time.Millisecond {
		t.Fatalf("应该按剩余时间继续倒计时：%v", d)
	}
	if e := h.waitEvent(t, events.TypeGuardPending); e.Seconds != 20 || e.Module != "firewall" {
		t.Fatalf("重启后应推送剩余秒数（零头进 1）：%+v", e)
	}
	if fw.get() != "changed" || fw.restoreCount() != 0 {
		t.Fatal("没过截止时间不应该恢复")
	}
	a, ok := h.g.Active(context.Background(), "firewall")
	if !ok || !a.Deadline.Equal(p.Deadline) {
		t.Fatalf("重启后应该还在等确认：%+v", a)
	}
	// 再调一次 Resume 不能重复登记、更不能恢复。
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.timers.fireAll() != 1 {
		t.Fatal("第二次 Resume 不应该再起一个倒计时")
	}
	if fw.get() != fakeSnapshot || fw.restoreCount() != 1 {
		t.Fatalf("继续倒计时到点后应该恢复且只恢复一次：%q %d", fw.get(), fw.restoreCount())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonTimeout(30*time.Second) {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

func TestResumeTokenStillConfirms(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	p := old.begin(t, spec("firewall", oldFW, "changed"))
	h, fw := restart(t, old, oldFW, baseNow.Add(5*time.Second), "firewall")
	if err := h.g.Confirm(context.Background(), p.Token); err != nil {
		t.Fatalf("重启后令牌仍然有效：%v", err)
	}
	if h.timers.fireAll() != 0 || fw.get() != "changed" {
		t.Fatal("确认后不应该恢复")
	}
}

func TestResumeExpiredRestoresNow(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	old.begin(t, spec("firewall", oldFW, "changed"))
	h, fw := restart(t, old, oldFW, baseNow.Add(31*time.Second), "firewall")
	if fw.get() != fakeSnapshot || fw.restoreCount() != 1 {
		t.Fatal("过了截止时间应该立刻恢复")
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonResumeExpired {
		t.Fatalf("库里状态不对：%+v", r)
	}
	h.waitEvent(t, events.TypeGuardReverted)
	if err := h.g.Resume(context.Background()); err != nil || fw.restoreCount() != 1 {
		t.Fatalf("再调 Resume 不能恢复第二次：%v %d", err, fw.restoreCount())
	}
}

func TestResumeUnknownKindFails(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	old.begin(t, spec("firewall", oldFW, "changed"))
	h, _ := restart(t, old, oldFW, baseNow.Add(time.Second), "")
	// 封口以前还没登记不算失败：模块可能只是还没来得及登记。
	if r := lastRow(t, h.db, "firewall"); r.status != StatusPending {
		t.Fatalf("封口以前不应该判失败：%+v", r)
	}
	mustCode(t, h.g.Seal(context.Background()), errs.GuardRestoreFailed)
	if r := lastRow(t, h.db, "firewall"); r.status != StatusFailed || r.reason != reasonUnknownKind {
		t.Fatalf("没登记的类型应该记 failed：%+v", r)
	}
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertMessage {
		t.Fatalf("应该推送 alert：%+v", e)
	}
}

func TestResumeDecryptFailed(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	old.begin(t, spec("firewall", oldFW, "changed"))
	if _, err := old.db.Exec(context.Background(), `UPDATE core_guard SET snapshot_enc = 'not-a-ciphertext'`); err != nil {
		t.Fatal(err)
	}
	h, fw := restart(t, old, oldFW, baseNow.Add(time.Second), "firewall")
	if r := lastRow(t, h.db, "firewall"); r.status != StatusFailed || r.reason != reasonDecryptFailed {
		t.Fatalf("快照解不开应该记 failed：%+v", r)
	}
	if fw.restoreCount() != 0 {
		t.Fatal("快照解不开时不能拿空快照去恢复")
	}
	h.waitEvent(t, events.TypeAlert)
}

// TestResumeAfterCrashMidApply 模拟“存档后、应用到一半面板崩了”：库里截止时间还是存档时的“现在”，重启后应立刻恢复。
func TestResumeAfterCrashMidApply(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	e := &entry{kind: "firewall", snapshot: oldFW.get(), timeout: DefaultTimeout, state: stateApplying, restore: oldFW.restore}
	if _, err := old.g.archive(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	oldFW.set("half applied") // 应用了一半，之后的步骤都没执行
	if r := lastRow(t, old.db, "firewall"); r.deadline != "2026-12-16T01:20:00Z" {
		t.Fatalf("存档时截止时间应该先写成“现在”：%+v", r)
	}
	h, fw := restart(t, old, oldFW, baseNow.Add(2*time.Second), "firewall")
	if fw.get() != fakeSnapshot {
		t.Fatalf("重启后应该立刻恢复到改动前：%q", fw.get())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

func TestResumeDatabaseClosed(t *testing.T) {
	db := openDB(t)
	h := newHarness(t, db, baseNow)
	_ = db.Close()
	if err := h.g.Resume(context.Background()); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("读库失败应该返回错误：%v", err)
	}
	// G7：没能检查上次未完成的改动，要提醒人用 SSH 确认。
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertResumeMessage {
		t.Fatalf("读库失败应该推送 alert：%+v", e)
	}
}

func TestResumeNothingPending(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatalf("没有记录时应该什么都不做：%v", err)
	}
	if h.timers.fireAll() != 0 {
		t.Fatal("没有记录时不应该起倒计时")
	}
}
