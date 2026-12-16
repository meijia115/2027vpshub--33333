package guard

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

func TestBeginSuccess(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	p := h.begin(t, spec("firewall", fw, "allow all"))
	if _, err := hex.DecodeString(p.Token); err != nil || len(p.Token) != 64 {
		t.Fatalf("令牌应该是 64 位十六进制：%q", p.Token)
	}
	if p.Kind != "firewall" || !p.Deadline.Equal(baseNow.Add(30*time.Second)) {
		t.Fatalf("返回内容不对：%+v", p)
	}
	if fw.get() != "allow all" {
		t.Fatal("Apply 应该已经执行")
	}
	if d, stopped := h.timers.last(t); d != 30*time.Second || stopped {
		t.Fatalf("应该启动 30 秒倒计时：%v %v", d, stopped)
	}
	e := h.waitEvent(t, events.TypeGuardPending)
	if e.Module != "firewall" || e.Seconds != 30 {
		t.Fatalf("guard.pending 内容不对：%+v", e)
	}
	r := lastRow(t, h.db, "firewall")
	if r.status != StatusPending || r.deadline != "2026-12-16T01:20:30Z" || r.token != tokenHash(p.Token) {
		t.Fatalf("库里的记录不对：%+v", r)
	}
	a, ok := h.g.Active(context.Background(), "firewall")
	if !ok || a.Token != "" || !a.Deadline.Equal(p.Deadline) {
		t.Fatalf("Active 应该返回不含令牌的副本：%+v %v", a, ok)
	}
}

func TestBeginSixtySecondsAndSelfCheckPass(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "panel_443")
	s := spec("panel_443", fw, "listen 443")
	s.Timeout = MaxTimeout
	checked := false
	s.SelfCheck = func(context.Context) error {
		checked = true
		return nil
	}
	p := h.begin(t, s)
	if !checked || !p.Deadline.Equal(baseNow.Add(60*time.Second)) {
		t.Fatalf("自检应执行、截止时间应为 60 秒后：%v %v", checked, p.Deadline)
	}
	if e := h.waitEvent(t, events.TypeGuardPending); e.Seconds != 60 {
		t.Fatalf("剩余秒数应为 60：%+v", e)
	}
}

func TestBeginRejectsBadSpec(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	for _, d := range []time.Duration{time.Second, 29 * time.Second, 61 * time.Second, -time.Second} {
		s := spec("firewall", fw, "x")
		s.Timeout = d
		if _, err := h.g.Begin(context.Background(), s); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("超时 %v 应该被拒绝：%v", d, err)
		}
	}
	s := spec("firewall", fw, "x")
	s.Apply = nil
	if _, err := h.g.Begin(context.Background(), s); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("Apply 为空应该被拒绝：%v", err)
	}
	if _, err := h.g.Begin(context.Background(), spec("nope", fw, "x")); !errs.Is(err, errs.GuardUnknownKind) {
		t.Fatalf("没登记的类型应该返回 guard.unknown_kind：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("被拒绝的改动不应该执行 Apply")
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("被拒绝后不应该占着这个类型")
	}
}

func TestBeginBusyPerKind(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	edge := h.register(t, "edge")
	h.begin(t, spec("firewall", fw, "first"))
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "second")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("同类型第二个 Begin 应该返回 guard.busy：%v", err)
	}
	if fw.get() != "first" {
		t.Fatal("被挡住的改动不应该执行")
	}
	h.begin(t, spec("edge", edge, "edge changed"))
	if _, ok := h.g.Active(context.Background(), "edge"); !ok {
		t.Fatal("不同类型互不影响")
	}
}

func TestBeginBusyDuringApply(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "x")
	var inner error
	var activeDuringApply bool
	s.Apply = func(ctx context.Context) error {
		_, inner = h.g.Begin(ctx, spec("firewall", fw, "y"))
		a, ok := h.g.Active(ctx, "firewall")
		activeDuringApply = ok && a.Deadline.IsZero()
		fw.set("x")
		return nil
	}
	h.begin(t, s)
	if !errs.Is(inner, errs.GuardBusy) || !activeDuringApply {
		t.Fatalf("应用中途同类型也算忙，Active 也应能看到：%v %v", inner, activeDuringApply)
	}
}

func TestBeginBusyFromDatabaseIndex(t *testing.T) {
	db := openDB(t)
	old := newHarness(t, db, baseNow)
	oldFW := old.register(t, "firewall")
	old.begin(t, spec("firewall", oldFW, "x"))
	// 新进程还没 Resume，内存里没有这条，靠部分唯一索引挡住。
	h := newHarness(t, db, baseNow)
	fw := h.register(t, "firewall")
	if _, err := h.g.Begin(context.Background(), spec("firewall", fw, "y")); !errs.Is(err, errs.GuardBusy) {
		t.Fatalf("库里已有 pending 应该返回 guard.busy：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("存档失败时不应该执行 Apply")
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("存档失败后应该放开这个类型")
	}
}

func TestBeginDatabaseClosed(t *testing.T) {
	db := openDB(t)
	h := newHarness(t, db, baseNow)
	fw := h.register(t, "firewall")
	_ = db.Close()
	_, err := h.g.Begin(context.Background(), spec("firewall", fw, "x"))
	if !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库坏了应该返回存库失败：%v", err)
	}
	if fw.get() != fakeSnapshot {
		t.Fatal("没存上档就绝不能动手")
	}
}
