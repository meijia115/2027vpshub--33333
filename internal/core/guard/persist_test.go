package guard

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

// TestBeginRejectsSpecPersistWithoutKindPersist：只有 Spec.Persist 没有 Kind.Persist 时直接拒绝，防止重启后确认却没保存（S2）。
func TestBeginRejectsSpecPersistWithoutKindPersist(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := &fakeFirewall{rules: fakeSnapshot}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore}); err != nil {
		t.Fatal(err)
	}
	s := spec("firewall", fw, "x")
	s.Persist = fw.persist
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.CoreInvalidArgument)
	var e *errs.Error
	if !errors.As(err, &e) || !strings.Contains(e.Detail, "kind=firewall") {
		t.Fatalf("Detail 应该写类型：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("被拒绝的改动不应该执行 Apply")
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("被拒绝后不应该占着这个类型")
	}
	// 两边都没有 Persist 的类型照常可用：确认时不需要保存，reason 直接清空。
	p := h.begin(t, spec("firewall", fw, "x"))
	if err := h.g.Confirm(context.Background(), p.Token); err != nil {
		t.Fatalf("不需要保存的改动确认应该成功：%v", err)
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != "" || fw.saveCount() != 0 {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

// TestConfirmAfterRestartUsesKindPersist：重启后才确认的改动，用新进程登记的 Kind.Persist 保存（S2）。
func TestConfirmAfterRestartUsesKindPersist(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	s := spec("firewall", oldFW, "changed")
	s.Persist = func(context.Context) error { return errFake } // 旧进程的闭包，重启后已经不存在
	p := old.begin(t, s)

	h := newHarness(t, old.db, baseNow.Add(5*time.Second))
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	fw := &fakeFirewall{rules: oldFW.get()}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore, Persist: fw.persist}); err != nil {
		t.Fatal(err)
	}
	if err := h.g.Seal(context.Background()); err != nil {
		t.Fatalf("所有类型都登记了，Seal 应该成功：%v", err)
	}
	if err := h.g.Confirm(context.Background(), p.Token); err != nil {
		t.Fatalf("重启后确认应该成功：%v", err)
	}
	if fw.saveCount() != 1 || fw.savedRules() != "changed" {
		t.Fatalf("应该用 Kind.Persist 把当前设置存下：%d %q", fw.saveCount(), fw.savedRules())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != "" {
		t.Fatalf("保存后应该清掉待落盘标记：%+v", r)
	}
}

// crashAfterConfirm 在旧进程里留下一条“确认写进库以后、保存以前面板崩了”的记录：
// 库里正是 Confirm 第一条 UPDATE 写下的样子（见 TestConfirmThenPersist 对“待落盘”的检查）。
func crashAfterConfirm(t *testing.T) *harness {
	t.Helper()
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	old.begin(t, spec("firewall", oldFW, "changed"))
	if _, err := old.db.Exec(context.Background(), `UPDATE core_guard SET status = ?, reason = ? WHERE kind = ?`,
		StatusConfirmed, reasonUnsaved, "firewall"); err != nil {
		t.Fatal(err)
	}
	return newHarness(t, old.db, baseNow.Add(time.Minute))
}

// TestCrashBeforePersistIsRepaired：重启后先 Resume、再登记，登记时补调 Kind.Persist，且只补一次（S2）。
func TestCrashBeforePersistIsRepaired(t *testing.T) {
	h := crashAfterConfirm(t)
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("已确认的改动不算正在进行")
	}
	fw := &fakeFirewall{rules: "changed"}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore, Persist: fw.persist}); err != nil {
		t.Fatal(err)
	}
	if fw.saveCount() != 1 || fw.savedRules() != "changed" || fw.restoreCount() != 0 {
		t.Fatalf("登记时应该补存一次、绝不恢复：%d %q %d", fw.saveCount(), fw.savedRules(), fw.restoreCount())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != "" {
		t.Fatalf("补存后应该清掉待落盘标记：%+v", r)
	}
	if err := h.g.Seal(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.g.Resume(context.Background()); err != nil || fw.saveCount() != 1 || h.timers.count() != 0 {
		t.Fatalf("再调 Resume 不能再补存，也不能倒计时：%v %d %d", err, fw.saveCount(), h.timers.count())
	}
}

// TestCrashBeforePersistRepairFails：补存失败推送 alert、写原因，不影响登记。
func TestCrashBeforePersistRepairFails(t *testing.T) {
	h := crashAfterConfirm(t)
	fw := &fakeFirewall{rules: "changed", saveFail: errFake}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore, Persist: fw.persist}); err != nil {
		t.Fatal(err)
	}
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertPersistMessage {
		t.Fatalf("补存失败应该推送 alert：%+v", e)
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != reasonPersistFailed {
		t.Fatalf("补存失败应该写原因，绝不当成已保存：%+v", r)
	}
}

// TestCrashBeforePersistKindMissingAtSeal：封口时类型仍没登记，没有函数可补存：写原因、推送 alert。
func TestCrashBeforePersistKindMissingAtSeal(t *testing.T) {
	h := crashAfterConfirm(t)
	if err := h.g.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.g.Seal(context.Background()); err != nil {
		t.Fatalf("没有 pending 行要判失败，Seal 不应该报错：%v", err)
	}
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertPersistMessage {
		t.Fatalf("没法补存应该推送 alert：%+v", e)
	}
	if r := lastRow(t, h.db, "firewall"); r.reason != reasonPersistFailed {
		t.Fatalf("没法补存应该写原因：%+v", r)
	}
}

// TestPersistIgnoresCallerCancel：调用方的 ctx 已取消，确认和保存照样完成；保存用的 ctx 带 60 秒上限（G5）。
func TestPersistIgnoresCallerCancel(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	var persistCtxErr error
	var hasDeadline bool
	s := spec("firewall", fw, "kept")
	s.Persist = func(ctx context.Context) error {
		persistCtxErr = ctx.Err()
		_, hasDeadline = ctx.Deadline()
		return fw.persist(ctx)
	}
	p := h.begin(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.g.Confirm(ctx, p.Token); err != nil {
		t.Fatalf("网页断开也要确认成功：%v", err)
	}
	if persistCtxErr != nil || !hasDeadline || fw.savedRules() != "kept" {
		t.Fatalf("保存不能跟随调用方取消，且要有时间上限：%v %v %q", persistCtxErr, hasDeadline, fw.savedRules())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != "" {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

// TestPersistTimeoutKeepsKindBusy：保存卡住超时返回 guard.persist_failed；它真正退出前这个类型一直占着。
func TestPersistTimeoutKeepsKindBusy(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	h.g.persistLimit = shortLimit
	fw := h.register(t, "firewall")
	wait, release := block(t)
	s := spec("firewall", fw, "x")
	s.Persist = func(context.Context) error {
		<-wait
		return nil
	}
	p := h.begin(t, s)
	mustCode(t, h.g.Confirm(context.Background(), p.Token), errs.GuardPersistFailed)
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != reasonPersistFailed || fw.get() != "x" {
		t.Fatalf("保存超时应该保持改动、写原因：%+v %q", r, fw.get())
	}
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "y")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("保存还在跑，新的 Begin 应该返回 guard.busy：%v", err)
	}
	release()
	waitFor(t, "放开这个类型", func() bool {
		_, ok := h.g.Active(context.Background(), "firewall")
		return !ok
	})
	h.begin(t, spec("firewall", fw, "y"))
}
