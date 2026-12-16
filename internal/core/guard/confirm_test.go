package guard

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

func TestConfirmThenPersist(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "allow all")
	var atPersist guardRow
	s.Persist = func(context.Context) error {
		// 持久化必须在“已确认”之后才执行（F2-08），而且库里要先记下“待落盘”，崩了重启能补存。
		atPersist = lastRow(t, h.db, "firewall")
		return nil
	}
	p := h.begin(t, s)
	h.clock.advance(29 * time.Second)
	if err := h.g.Confirm(context.Background(), p.Token); err != nil {
		t.Fatalf("截止前确认应该成功：%v", err)
	}
	if atPersist.status != StatusConfirmed || atPersist.reason != reasonUnsaved {
		t.Fatalf("Persist 执行时状态应该已是 confirmed、原因是“待落盘”：%+v", atPersist)
	}
	if fw.saveCount() != 0 {
		t.Fatal("Spec.Persist 优先，不应该再调 Kind.Persist")
	}
	if _, stopped := h.timers.last(t); !stopped {
		t.Fatal("确认后倒计时应该停掉")
	}
	if h.timers.fireAll() != 0 || fw.get() != "allow all" || fw.restoreCount() != 0 {
		t.Fatal("确认后不应该再恢复")
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("确认后不应该再算正在等确认")
	}
	if err := h.g.Confirm(context.Background(), p.Token); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("同一个令牌用第二次应该失效：%v", err)
	}
	if r := lastRow(t, h.db, "firewall"); r.status != StatusConfirmed || r.reason != "" {
		t.Fatalf("库里状态不对：%+v", r)
	}
}

func TestConfirmBadTokens(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	for _, tok := range []string{"", "garbage", strings.Repeat("0", 64), strings.ToUpper(p.Token), p.Token[:63]} {
		if err := h.g.Confirm(context.Background(), tok); !errs.Is(err, errs.GuardTokenInvalid) {
			t.Fatalf("乱填的令牌 %q 应该返回 guard.token_invalid：%v", tok, err)
		}
	}
	// 到了截止时间（计时器还没来得及触发）也不能再确认。
	h.clock.advance(30 * time.Second)
	if err := h.g.Confirm(context.Background(), p.Token); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("过期的令牌应该失效：%v", err)
	}
	h.timers.fireAll()
	if fw.get() != fakeSnapshot || lastRow(t, h.db, "firewall").status != StatusReverted {
		t.Fatal("过期后应该自动恢复")
	}
}

func TestConfirmPersistFailed(t *testing.T) {
	secret.RegisterRedact("FAKE_SECRET_persist_panic")
	for name, persist := range map[string]func(context.Context) error{
		"error": func(context.Context) error { return errFake },
		"panic": func(context.Context) error { panic("disk FAKE_SECRET_persist_panic") },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, openDB(t), baseNow)
			fw := h.register(t, "firewall")
			s := spec("firewall", fw, "kept")
			s.Persist = persist
			p := h.begin(t, s)
			err := h.g.Confirm(context.Background(), p.Token)
			mustCode(t, err, errs.GuardPersistFailed)
			if pub := errs.ToPublic(err); !strings.Contains(pub.What, "设置已保留") {
				t.Fatalf("说明应该告诉人设置已保留：%+v", pub)
			}
			r := lastRow(t, h.db, "firewall")
			if r.status != StatusConfirmed || r.reason != reasonPersistFailed || fw.get() != "kept" {
				t.Fatalf("持久化失败应保持改动和 confirmed：%+v %q", r, fw.get())
			}
			mustNotContain(t, "日志", h.logs.String(), "FAKE_SECRET_persist_panic")
		})
	}
}

func TestConfirmDatabaseFailureRearms(t *testing.T) {
	db := openDB(t)
	h := newHarness(t, db, baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	_ = db.Close()
	if err := h.g.Confirm(context.Background(), p.Token); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("库写不进去时不能算确认成功：%v", err)
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); !ok {
		t.Fatal("确认没写成功，应该放回等确认")
	}
	// 放回去以后照样会到点恢复（即使库已经坏了，也要先把设置恢复）。
	if h.timers.fireAll() != 1 || fw.get() != fakeSnapshot {
		t.Fatal("重新倒计时到点后应该恢复")
	}
}

func TestConfirmRowChangedElsewhere(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	if _, err := h.db.Exec(context.Background(), `UPDATE core_guard SET status = 'failed' WHERE kind = 'firewall'`); err != nil {
		t.Fatal(err)
	}
	if err := h.g.Confirm(context.Background(), p.Token); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("库里已不是 pending，条件更新改不到，应该返回 guard.token_invalid：%v", err)
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); !ok {
		t.Fatal("没确认成功的改动应该放回倒计时，到点恢复")
	}
}

func TestRevertNow(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "x"))
	if err := h.g.RevertNow(context.Background(), "garbage"); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("乱填的令牌应该失效：%v", err)
	}
	if err := h.g.RevertNow(context.Background(), p.Token); err != nil {
		t.Fatalf("立即恢复应该成功：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("立即恢复后应该回到原样")
	}
	r := lastRow(t, h.db, "firewall")
	if r.status != StatusReverted || r.reason != reasonManual {
		t.Fatalf("库里状态不对：%+v", r)
	}
	if e := h.waitEvent(t, events.TypeGuardReverted); e.Module != "firewall" || e.Reason != reasonManual {
		t.Fatalf("guard.reverted 内容不对：%+v", e)
	}
	if err := h.g.RevertNow(context.Background(), p.Token); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("恢复过的令牌再用应该失效：%v", err)
	}
	if err := h.g.Confirm(context.Background(), p.Token); !errs.Is(err, errs.GuardTokenInvalid) {
		t.Fatalf("恢复过的改动不能再确认：%v", err)
	}
	if h.timers.fireAll() != 0 || fw.restoreCount() != 1 {
		t.Fatal("只能恢复一次")
	}
}

func TestActiveUnknownKind(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	if p, ok := h.g.Active(context.Background(), "nope"); ok || p != nil {
		t.Fatalf("没有改动时应该返回 nil、false：%+v", p)
	}
}

// TestConfirmRacesTimeout 让确认和到点同时发生：只能有一个生效，而且库里状态和假防火墙的实际内容一致。
func TestConfirmRacesTimeout(t *testing.T) {
	db := openDB(t)
	for i := 0; i < 20; i++ {
		h := newHarness(t, db, baseNow)
		fw := h.register(t, "firewall")
		p := h.begin(t, spec("firewall", fw, "changed"))
		var wg sync.WaitGroup
		var confirmErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			confirmErr = h.g.Confirm(context.Background(), p.Token)
		}()
		go func() {
			defer wg.Done()
			h.timers.fireAll()
		}()
		wg.Wait()
		r := lastRow(t, db, "firewall")
		switch {
		case confirmErr == nil:
			if r.status != StatusConfirmed || fw.get() != "changed" || fw.restoreCount() != 0 {
				t.Fatalf("确认赢了，就不能再恢复：%+v %q", r, fw.get())
			}
		case errs.Is(confirmErr, errs.GuardTokenInvalid):
			if r.status != StatusReverted || fw.get() != fakeSnapshot || fw.restoreCount() != 1 {
				t.Fatalf("到点赢了，就应该恢复且只恢复一次：%+v %q", r, fw.get())
			}
		default:
			t.Fatalf("意外的错误：%v", confirmErr)
		}
	}
}
