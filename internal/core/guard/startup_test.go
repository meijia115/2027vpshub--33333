package guard

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

// leaveThree 在旧进程里留下三条等确认的改动，都在 baseNow 开始：firewall 30 秒、edge 60 秒、panel_443 30 秒。
// 新进程在 45 秒后启动时：firewall 已过截止时间，edge 还剩 15 秒，panel_443 用来模拟“这次没有模块登记”。
func leaveThree(t *testing.T) (*harness, map[string]string) {
	t.Helper()
	old := newHarness(t, openDB(t), baseNow)
	tokens := map[string]string{}
	for _, kind := range []string{"firewall", "edge", "panel_443"} {
		fw := old.register(t, kind)
		s := spec(kind, fw, kind+" changed")
		if kind == "edge" {
			s.Timeout = MaxTimeout
		}
		tokens[kind] = old.begin(t, s).Token
	}
	return old, tokens
}

// TestStartupResumeRegisterSeal 严格按“先 Resume → 再 RegisterKind → 再 Seal”的启动顺序（F1）。
func TestStartupResumeRegisterSeal(t *testing.T) {
	ctx := context.Background()
	old, tokens := leaveThree(t)
	h := newHarness(t, old.db, baseNow.Add(45*time.Second))
	if err := h.g.Resume(ctx); err != nil {
		t.Fatalf("Resume 应该成功：%v", err)
	}
	// 挂起期间：不判失败、不恢复、不倒计时，但算正在进行，Begin 返回 guard.busy。
	for _, kind := range []string{"firewall", "edge", "panel_443"} {
		if _, ok := h.g.Active(ctx, kind); !ok {
			t.Fatalf("挂起的 %s 应该算正在进行", kind)
		}
		if r := lastRow(t, h.db, kind); r.status != StatusPending {
			t.Fatalf("类型还没登记，不能判失败：%+v", r)
		}
	}
	if _, err := h.g.Begin(ctx, Spec{Kind: "firewall", Snapshot: "s", Apply: func(context.Context) error { return nil }}); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("挂起期间 Begin 应该返回 guard.busy：%v", err)
	}
	if h.timers.count() != 0 {
		t.Fatal("挂起期间不应该起倒计时")
	}

	// 登记已过截止时间的类型 → 立刻恢复。
	fw := &fakeFirewall{rules: "firewall changed"}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore}); err != nil {
		t.Fatal(err)
	}
	if fw.get() != fakeSnapshot || fw.restoreCount() != 1 {
		t.Fatalf("已过期的应该在登记时立刻恢复：%q %d", fw.get(), fw.restoreCount())
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonResumeExpired {
		t.Fatalf("库里状态不对：%+v", r)
	}

	// 登记没过截止时间的类型 → 按剩余时间接着倒计时，令牌仍有效。
	edge := &fakeFirewall{rules: "edge changed"}
	if err := h.g.RegisterKind(Kind{Name: "edge", Restore: edge.restore}); err != nil {
		t.Fatal(err)
	}
	if d, _ := h.timers.last(t); d != 15*time.Second || edge.restoreCount() != 0 {
		t.Fatalf("应该按剩余 15 秒继续倒计时：%v %d", d, edge.restoreCount())
	}
	if e := h.waitEvent(t, events.TypeGuardPending); e.Module != "edge" || e.Seconds != 15 {
		t.Fatalf("guard.pending 内容不对：%+v", e)
	}
	h.clock.advance(15 * time.Second)
	if h.timers.fireAll() != 1 || edge.get() != fakeSnapshot {
		t.Fatal("继续倒计时到点后应该恢复")
	}
	if r := lastRow(t, h.db, "edge"); r.status != StatusReverted || r.reason != reasonTimeout(60*time.Second) {
		t.Fatalf("库里状态不对：%+v", r)
	}
	if err := h.g.Confirm(ctx, tokens["edge"]); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("恢复以后令牌应该失效：%v", err)
	}

	// 封口：仍没登记的记 failed、推送 alert。
	mustCode(t, h.g.Seal(ctx), errs.GuardRestoreFailed)
	if r := lastRow(t, h.db, "panel_443"); r.status != StatusFailed || r.reason != reasonUnknownKind {
		t.Fatalf("封口时还没登记的应该记 failed：%+v", r)
	}
	if e := h.waitEvent(t, events.TypeAlert); e.Message != AlertMessage {
		t.Fatalf("应该推送 alert：%+v", e)
	}
	if _, ok := h.g.Active(ctx, "panel_443"); ok {
		t.Fatal("记了 failed 以后应该放开这个类型")
	}
	// 封口后登记的类型照常可用；再封口一次什么也不做。
	panel := h.register(t, "panel_443")
	h.begin(t, spec("panel_443", panel, "listen 443"))
	if err := h.g.Seal(ctx); err != nil {
		t.Fatalf("重复 Seal 不应该报错：%v", err)
	}
}

// TestStartupRegisterThenResume：先 RegisterKind 再 Resume 也一样正确。
func TestStartupRegisterThenResume(t *testing.T) {
	ctx := context.Background()
	old, tokens := leaveThree(t)
	h := newHarness(t, old.db, baseNow.Add(45*time.Second))
	fw := &fakeFirewall{rules: "firewall changed"}
	edge := &fakeFirewall{rules: "edge changed"}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore}); err != nil {
		t.Fatal(err)
	}
	if err := h.g.RegisterKind(Kind{Name: "edge", Restore: edge.restore, Persist: edge.persist}); err != nil {
		t.Fatal(err)
	}
	if err := h.g.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if fw.get() != fakeSnapshot || fw.restoreCount() != 1 {
		t.Fatal("已过期的应该立刻恢复")
	}
	if d, _ := h.timers.last(t); d != 15*time.Second || edge.restoreCount() != 0 {
		t.Fatalf("没过期的应该继续倒计时：%v", d)
	}
	if r := lastRow(t, h.db, "panel_443"); r.status != StatusPending {
		t.Fatalf("封口以前不能判失败：%+v", r)
	}
	mustCode(t, h.g.Seal(ctx), errs.GuardRestoreFailed)
	if r := lastRow(t, h.db, "panel_443"); r.status != StatusFailed {
		t.Fatalf("封口后应该记 failed：%+v", r)
	}
	if err := h.g.Confirm(ctx, tokens["edge"]); err != nil {
		t.Fatalf("重启后令牌仍然有效：%v", err)
	}
	if edge.saveCount() != 1 || edge.savedRules() != "edge changed" || h.timers.fireAll() != 0 {
		t.Fatal("确认后应该用 Kind.Persist 保存，且不再恢复")
	}
}

// TestResumeTwiceConcurrently：两次 Resume 同时跑，同一行只处理一次（G1）。
func TestResumeTwiceConcurrently(t *testing.T) {
	ctx := context.Background()
	old, _ := leaveThree(t)
	h := newHarness(t, old.db, baseNow.Add(45*time.Second))
	fw := &fakeFirewall{rules: "firewall changed"}
	edge := &fakeFirewall{rules: "edge changed"}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore}); err != nil {
		t.Fatal(err)
	}
	if err := h.g.RegisterKind(Kind{Name: "edge", Restore: edge.restore}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = h.g.Resume(ctx)
		}()
	}
	wg.Wait()
	if results[0] != nil || results[1] != nil {
		t.Fatalf("Resume 应该成功：%v %v", results[0], results[1])
	}
	if fw.restoreCount() != 1 || h.timers.count() != 1 {
		t.Fatalf("过期的只恢复一次、没过期的只起一个倒计时：%d %d", fw.restoreCount(), h.timers.count())
	}
	if err := h.g.Resume(ctx); err != nil || fw.restoreCount() != 1 || h.timers.count() != 1 {
		t.Fatalf("第三次 Resume 也不能重复处理：%v %d %d", err, fw.restoreCount(), h.timers.count())
	}
}

// TestResumeNeverRestartsConfirmed：保存进行中（库里是“已确认、待落盘”）又调 Resume，这一行不能被补存或重新倒计时（G1）。
func TestResumeNeverRestartsConfirmed(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, openDB(t), baseNow)
	fw := &fakeFirewall{rules: fakeSnapshot}
	var resumeErr error
	persist := func(ctx context.Context) error {
		resumeErr = h.g.Resume(ctx)
		return fw.persist(ctx)
	}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore, Persist: persist}); err != nil {
		t.Fatal(err)
	}
	p := h.begin(t, spec("firewall", fw, "changed"))
	if err := h.g.Resume(ctx); err != nil || h.timers.count() != 1 {
		t.Fatalf("自己写的行不能被 Resume 再接管：%v %d", err, h.timers.count())
	}
	if err := h.g.Confirm(ctx, p.Token); err != nil {
		t.Fatal(err)
	}
	if resumeErr != nil || fw.saveCount() != 1 || h.timers.count() != 1 || h.timers.fireAll() != 0 {
		t.Fatalf("已确认的行只能保存一次、绝不重新倒计时：%v %d %d", resumeErr, fw.saveCount(), h.timers.count())
	}
	if err := h.g.Resume(ctx); err != nil || fw.saveCount() != 1 || fw.restoreCount() != 0 {
		t.Fatalf("确认后再 Resume 什么也不做：%v %d %d", err, fw.saveCount(), fw.restoreCount())
	}
}

// TestResumeCapsRemaining：系统时间往回跳过，库里的截止时间看起来还很远，剩余时间最多按 60 秒算（G3）。
func TestResumeCapsRemaining(t *testing.T) {
	old := newHarness(t, openDB(t), baseNow)
	oldFW := old.register(t, "firewall")
	old.begin(t, spec("firewall", oldFW, "changed"))
	now := baseNow.Add(-10 * time.Minute)
	h, fw := restart(t, old, oldFW, now, "firewall")
	if d, _ := h.timers.last(t); d != MaxTimeout {
		t.Fatalf("剩余时间应该封顶 60 秒：%v", d)
	}
	if a, ok := h.g.Active(context.Background(), "firewall"); !ok || !a.Deadline.Equal(now.Add(MaxTimeout)) {
		t.Fatalf("截止时间应该按封顶后的算：%+v", a)
	}
	if e := h.waitEvent(t, events.TypeGuardPending); e.Seconds != 60 {
		t.Fatalf("剩余秒数应为 60：%+v", e)
	}
	if h.timers.fireAll() != 1 || fw.get() != fakeSnapshot {
		t.Fatal("到点后应该恢复")
	}
}
