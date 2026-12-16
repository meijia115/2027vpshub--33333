package guard

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/events"
)

// t02Before 是改动前的假防火墙内容：多行、带空格、带中文、带结尾换行，用来证明恢复后逐字一致。
const t02Before = "*filter\n-A INPUT -p tcp --dport 22 -j ACCEPT\n-A INPUT -s 203.0.113.7 -j DROP  # 封掉的扫描器\n-A INPUT -s 2001:db8::1 -j ACCEPT\nCOMMIT\n"

// TestT02TimeoutRestoresExactly 是 T-02：改了防火墙却没在 30 秒内确认，自动恢复后和改动前逐字一致。
func TestT02TimeoutRestoresExactly(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := &fakeFirewall{rules: t02Before}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: fw.restore}); err != nil {
		t.Fatal(err)
	}
	p := h.begin(t, Spec{
		Kind:     "firewall",
		Snapshot: fw.get(),
		Apply: func(context.Context) error {
			fw.set("*filter\n-P INPUT DROP\nCOMMIT\n") // 一条会把自己锁在外面的规则
			return nil
		},
	})
	if fw.get() == t02Before {
		t.Fatal("Apply 应该改动了假防火墙")
	}
	h.clock.advance(30 * time.Second)
	if h.timers.fireAll() != 1 {
		t.Fatal("应该正好有一个倒计时到点")
	}
	if got := fw.get(); got != t02Before {
		t.Fatalf("恢复后必须和改动前逐字一致：\n得到 %q\n应为 %q", got, t02Before)
	}
	e := h.waitEvent(t, events.TypeGuardReverted)
	if e.Module != "firewall" || e.Reason != "30 秒内没有确认，已自动恢复" {
		t.Fatalf("guard.reverted 内容不对：%+v", e)
	}
	r := lastRow(t, h.db, "firewall")
	if r.status != StatusReverted || r.reason != "30 秒内没有确认，已自动恢复" {
		t.Fatalf("库里状态不对：%+v", r)
	}
	if _, ok := h.g.Active(context.Background(), "firewall"); ok {
		t.Fatal("恢复后不应该再锁着这个类型")
	}
	if err := h.g.Confirm(context.Background(), p.Token); err == nil {
		t.Fatal("恢复以后令牌不能再确认")
	}
}

// TestT02RestartRestoresExactly 是 T-02 的模拟重启版：倒计时中面板重启，新进程接着倒计时，到点后同样逐字恢复。
func TestT02RestartRestoresExactly(t *testing.T) {
	db := openDB(t)
	old := newHarness(t, db, baseNow)
	oldFW := &fakeFirewall{rules: t02Before}
	if err := old.g.RegisterKind(Kind{Name: "firewall", Restore: oldFW.restore}); err != nil {
		t.Fatal(err)
	}
	old.begin(t, spec("firewall", oldFW, "*filter\n-P INPUT DROP\nCOMMIT\n"))

	// 新进程：内存里什么都没有，只能靠库里的加密快照恢复。
	h, fw := restart(t, old, oldFW, baseNow.Add(12*time.Second), "firewall")
	if fw.get() == t02Before {
		t.Fatal("没到截止时间，不应该提前恢复")
	}
	h.clock.advance(18 * time.Second)
	if h.timers.fireAll() != 1 {
		t.Fatal("重启后应该接着倒计时")
	}
	if got := fw.get(); got != t02Before {
		t.Fatalf("重启后恢复也必须逐字一致：\n得到 %q\n应为 %q", got, t02Before)
	}
}

// TestSecretsNeverStoredOrLeaked 检查：库里找不到令牌原文、快照是密文；日志和事件里也没有令牌和快照里的秘密。
func TestSecretsNeverStoredOrLeaked(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	fw := h.register(t, "firewall")
	s := spec("firewall", fw, "x")
	s.SelfCheck = func(context.Context) error { return errFake }
	if _, err := h.g.Begin(context.Background(), s); err == nil {
		t.Fatal("自检失败应该返回错误")
	}
	p := h.begin(t, spec("firewall", fw, "y"))

	rows, err := h.db.Query(context.Background(), `SELECT token, kind, snapshot_enc, deadline_at, status, reason, created_at, updated_at FROM core_guard`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rows.Close() })
	var all strings.Builder
	for rows.Next() {
		var c [8]string
		if err := rows.Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5], &c[6], &c[7]); err != nil {
			t.Fatal(err)
		}
		all.WriteString(strings.Join(c[:], "|") + "\n")
		if c[2] == fakeSnapshot || strings.Contains(c[2], "allow 22") {
			t.Fatalf("快照必须是密文：%q", c[2])
		}
		if dec, err := h.db.Decrypt(c[2]); err != nil || dec != fakeSnapshot {
			t.Fatalf("密文应该能解回原快照：%v", err)
		}
	}
	mustNotContain(t, "数据库", all.String(), p.Token)
	mustNotContain(t, "数据库", all.String(), "FAKE_SECRET_snapshot_key")
	if !strings.Contains(all.String(), tokenHash(p.Token)) {
		t.Fatal("库里应该存令牌的 SHA-256 指纹")
	}
	mustNotContain(t, "日志", h.logs.String(), p.Token)
	mustNotContain(t, "日志", h.logs.String(), "FAKE_SECRET_snapshot_key")
	for {
		select {
		case e := <-h.events:
			text := e.Type + e.TaskID + e.Module + e.Message + e.Reason
			mustNotContain(t, "事件", text, p.Token)
			mustNotContain(t, "事件", text, "FAKE_SECRET_snapshot_key")
		default:
			return
		}
	}
}
