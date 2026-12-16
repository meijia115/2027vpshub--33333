package guard

import (
	"context"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

// shortLimit 是测试里替换用的回调时间上限：真实等待只有几十毫秒。
const shortLimit = 20 * time.Millisecond

// TestApplyTimeoutRestores：Apply 卡住不返回（连 ctx 取消也不理），超过上限按应用失败先恢复一次（S1）；
// 卡住期间类型一直占着，回调晚到、把改动写回去以后再恢复一次，然后才放开类型（第 3 轮）。
func TestApplyTimeoutRestores(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	h.g.applyLimit = shortLimit
	fw := h.register(t, "firewall")
	wait, release := block(t)
	s := spec("firewall", fw, "x")
	s.Apply = func(context.Context) error {
		fw.set("x")
		<-wait
		fw.set("x late")
		return nil
	}
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.GuardApplyFailed)
	checkSlowAbort(t, h, fw, release, reasonApplyFailed)
}

// TestSelfCheckTimeoutRestores：SelfCheck 卡住，超过上限按自检不通过先恢复一次；回调拿到的 ctx 到点也会取消。
// 回调晚到、把改动写回去以后再恢复一次，然后才放开类型（第 3 轮）。
func TestSelfCheckTimeoutRestores(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	h.g.selfCheckLimit = shortLimit
	fw := h.register(t, "firewall")
	wait, release := block(t)
	s := spec("firewall", fw, "deny all")
	s.SelfCheck = func(ctx context.Context) error {
		<-ctx.Done()
		<-wait
		fw.set("deny all late")
		return ctx.Err()
	}
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.GuardSelfcheckFailed)
	checkSlowAbort(t, h, fw, release, reasonSelfcheck)
}

// checkSlowAbort 检查回调超时后的收尾：已先恢复一次、库里仍是 pending、没有倒计时、类型占着（Begin 返回 guard.busy，
// Active 返回 true 且不含令牌）；放行回调、让它晚到地写回改动后，再恢复一次，最终和改动前逐字一致，
// 库里记成 reverted，然后类型放开、可以再次 Begin。
func checkSlowAbort(t *testing.T, h *harness, fw *fakeFirewall, release func(), reason string) {
	t.Helper()
	if fw.restoreCount() != 1 || fw.get() != fakeSnapshot {
		t.Fatalf("超时后应该先恢复一次：%d %q", fw.restoreCount(), fw.get())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusPending {
		t.Fatalf("回调还没结束，库里应该还是 pending：%+v", r)
	}
	if p, ok := h.g.Active(context.Background(), "firewall"); !ok || p.Token != "" {
		t.Fatalf("回调还没结束，类型应该占着且不含令牌：%v %v", p, ok)
	}
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "y")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("回调还没结束，新的 Begin 应该返回 guard.busy：%v", err)
	}
	if h.timers.count() != 0 {
		t.Fatal("回调超时不应该启动倒计时")
	}
	release()
	waitFor(t, "放开这个类型", func() bool {
		_, ok := h.g.Active(context.Background(), "firewall")
		return !ok
	})
	if fw.restoreCount() != 2 || fw.get() != fakeSnapshot {
		t.Fatalf("回调结束后应该再恢复一次，最终和改动前逐字一致：%d %q", fw.restoreCount(), fw.get())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reason {
		t.Fatalf("库里状态不对：%+v", r)
	}
	h.begin(t, spec("firewall", fw, "z"))
}

// TestSelfCheckPanicRestores：SelfCheck panic 被兜住，按自检不通过恢复，之后照常可用。
func TestSelfCheckPanicRestores(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "deny all")
	s.SelfCheck = func(context.Context) error { panic("selfcheck boom") }
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.GuardSelfcheckFailed)
	if fw.get() != fakeSnapshot {
		t.Fatalf("自检 panic 应该恢复原样：%q", fw.get())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonSelfcheck {
		t.Fatalf("库里状态不对：%+v", r)
	}
	h.begin(t, spec("firewall", fw, "again"))
}

// TestRestoreTimeoutKeepsKindBusy：恢复超时记 failed、推送 alert；恢复函数真正退出前这个类型一直占着（G2）。
func TestRestoreTimeoutKeepsKindBusy(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	h.g.restoreLimit = shortLimit
	wait, release := block(t)
	restore := func(context.Context, string) error {
		<-wait
		return nil
	}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: restore}); err != nil {
		t.Fatal(err)
	}
	fw := &fakeFirewall{rules: fakeSnapshot}
	p := h.begin(t, spec("firewall", fw, "x"))
	mustCode(t, h.g.RevertNow(context.Background(), p.Token), errs.GuardRestoreFailed)
	if r := lastRow(t, h.db, "firewall"); r.status != StatusFailed || r.reason != reasonRestoreSlow {
		t.Fatalf("恢复超时应该记 failed：%+v", r)
	}
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertMessage {
		t.Fatalf("alert 内容不对：%+v", e)
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); !ok {
		t.Fatal("恢复函数还没退出，这个类型应该继续占着")
	}
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "y")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("旧的恢复还在跑，新的 Begin 应该返回 guard.busy：%v", err)
	}
	if fw.get() != "x" {
		t.Fatal("被挡住的改动不应该执行")
	}
	release()
	waitFor(t, "放开这个类型", func() bool {
		_, ok := h.g.Active(context.Background(), "firewall")
		return !ok
	})
	h.begin(t, spec("firewall", fw, "y"))
}

// failReverted 装一个触发器，让“记成 reverted”的写库一直出错，模拟硬盘满了；返回拆掉它的函数。
func failReverted(t *testing.T, h *harness) func() {
	t.Helper()
	if _, err := h.db.Exec(context.Background(), `CREATE TRIGGER test_fail_reverted BEFORE UPDATE OF status ON core_guard
WHEN NEW.status = 'reverted' BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := h.db.Exec(context.Background(), `DROP TRIGGER test_fail_reverted`); err != nil {
			t.Fatal(err)
		}
	}
}

// TestRevertedRecordRetried：恢复成功但写最终状态失败，后台重试写库，写成功就停（G4）。
func TestRevertedRecordRetried(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	drop := failReverted(t, h)
	if err := h.g.RevertNow(context.Background(), p.Token); err != nil {
		t.Fatalf("设置已经恢复，不能报恢复失败：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("应该已经恢复原样")
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusPending {
		t.Fatalf("写库失败时库里应该还是 pending：%+v", r)
	}
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "y")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("库里还是 pending，新的 Begin 应该返回 guard.busy：%v", err)
	}
	if h.retries.fireAll() != 1 || lastRow(t, h.db, "firewall").status != StatusPending {
		t.Fatal("第 1 次重试仍失败，库里应该还是 pending")
	}
	drop()
	if h.retries.fireAll() != 1 {
		t.Fatal("失败后应该再安排一次重试")
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonManual {
		t.Fatalf("重试成功后应该记成 reverted：%+v", r)
	}
	if h.retries.fireAll() != 0 {
		t.Fatal("写成功后不应该再重试")
	}
	h.begin(t, spec("firewall", fw, "z"))
}

// TestRevertedRecordGivesUpWithAlert：重试 5 次都失败就推送 alert，间隔越来越长。
func TestRevertedRecordGivesUpWithAlert(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	failReverted(t, h)
	if err := h.g.RevertNow(context.Background(), p.Token); err != nil {
		t.Fatalf("设置已经恢复，不能报恢复失败：%v", err)
	}
	for i := range finalRetryDelays {
		if h.retries.fireAll() != 1 {
			t.Fatalf("第 %d 次重试没有安排", i+1)
		}
	}
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertRecordMessage {
		t.Fatalf("重试用完应该推送 alert：%+v", e)
	}
	if h.retries.fireAll() != 0 {
		t.Fatal("重试用完后不应该再安排")
	}
	h.retries.mu.Lock()
	defer h.retries.mu.Unlock()
	for i, x := range h.retries.timers {
		if x.d != finalRetryDelays[i] || (i > 0 && x.d <= h.retries.timers[i-1].d) {
			t.Fatalf("第 %d 次重试的间隔不对：%v", i+1, x.d)
		}
	}
}
