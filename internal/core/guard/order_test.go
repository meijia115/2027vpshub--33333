package guard

import (
	"context"
	"sync"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// TestBeginRejectsEmptySnapshot：空快照什么也恢复不出来，直接拒绝、不动手（A3）。
func TestBeginRejectsEmptySnapshot(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "x")
	s.Snapshot = ""
	_, err := h.g.Begin(context.Background(), s)
	mustCode(t, err, errs.CoreInvalidArgument)
	if fw.get() != fakeSnapshot || h.timers.count() != 0 {
		t.Fatal("被拒绝的改动不应该执行")
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("被拒绝后不应该占着这个类型")
	}
}

// TestApplySeesArchivedRow：Apply 执行时库里已经有 pending 行，截止时间等于“现在”——先存档再动手。
func TestApplySeesArchivedRow(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	var at guardRow
	s := spec("firewall", fw, "x")
	s.Apply = func(context.Context) error {
		at = lastRow(t, h.db, "firewall")
		fw.set("x")
		return nil
	}
	p := h.begin(t, s)
	if at.status != StatusPending || at.deadline != "2026-12-16T01:20:00Z" || at.token != tokenHash(p.Token) || at.snapshotEnc == "" {
		t.Fatalf("Apply 时库里应该已有 pending 行、截止时间等于现在：%+v", at)
	}
}

// TestRevertNowWithCanceledContext：网页断开（ctx 已取消）也要把设置恢复、记下。
func TestRevertNowWithCanceledContext(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.g.RevertNow(ctx, p.Token); err != nil {
		t.Fatalf("ctx 已取消也要恢复成功：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("应该恢复原样")
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusReverted || r.reason != reasonManual {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

// TestConfirmWithCanceledContext：网页断开（ctx 已取消）确认照样成功，并用 Kind.Persist 保存。
func TestConfirmWithCanceledContext(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "kept"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.g.Confirm(ctx, p.Token); err != nil {
		t.Fatalf("ctx 已取消也要确认成功：%v", err)
	}
	if fw.saveCount() != 1 || fw.savedRules() != "kept" || h.timers.fireAll() != 0 {
		t.Fatal("确认后应该保存、不再恢复")
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != "" {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

// TestRevertNowRacesConfirm：“立即恢复”和“确认保留”同时点，只有一个生效，库里状态和假防火墙的实际内容一致。
func TestRevertNowRacesConfirm(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		h := newHarness(t, db, baseNow)
		fw := h.register(t, "firewall")
		p := h.begin(t, spec("firewall", fw, "changed"))
		var wg sync.WaitGroup
		var confirmErr, revertErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			confirmErr = h.g.Confirm(ctx, p.Token)
		}()
		go func() {
			defer wg.Done()
			revertErr = h.g.RevertNow(ctx, p.Token)
		}()
		wg.Wait()
		r := lastRow(t, db, "firewall")
		switch {
		case confirmErr == nil && errs.Is(revertErr, errs.GuardTokenInvalid):
			if r.status != StatusConfirmed || fw.get() != "changed" || fw.restoreCount() != 0 || fw.saveCount() != 1 {
				t.Fatalf("确认赢了，就不能再恢复：%+v %q", r, fw.get())
			}
		case revertErr == nil && errs.Is(confirmErr, errs.GuardTokenInvalid):
			if r.status != StatusReverted || fw.get() != fakeSnapshot || fw.restoreCount() != 1 || fw.saveCount() != 0 {
				t.Fatalf("恢复赢了，就不能再确认、保存：%+v %q", r, fw.get())
			}
		default:
			t.Fatalf("只能有一个生效：确认 %v，恢复 %v", confirmErr, revertErr)
		}
	}
}
