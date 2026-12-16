package guard

import (
	"context"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func TestNewDefaults(t *testing.T) {
	db := openDB(t)
	g := New(db, nil, nil, nil)
	if g.logger == nil || g.hub == nil || g.now == nil || g.afterFunc == nil || g.retryAfter == nil {
		t.Fatal("日志器、推送中心、时钟、计时器为空时都应该有默认值")
	}
	if g.restoreLimit != 60*time.Second || g.applyLimit != 60*time.Second || g.selfCheckLimit != 30*time.Second || g.persistLimit != 60*time.Second {
		t.Fatalf("回调时间上限默认应为 恢复 60 秒、应用 60 秒、自检 30 秒、保存 60 秒：%v %v %v %v",
			g.restoreLimit, g.applyLimit, g.selfCheckLimit, g.persistLimit)
	}
	if d := time.Since(g.now()); d < 0 || d > time.Minute {
		t.Fatalf("默认时钟应该是系统时间：%v", g.now())
	}
	// 默认计时器是真的 time.AfterFunc：设一个很长的再停掉，证明能停。
	s := g.afterFunc(time.Hour, func() {})
	if !s.Stop() {
		t.Fatal("还没到点的计时器应该能停下")
	}
}

func TestRegisterKind(t *testing.T) {
	h := newHarness(t, openDB(t), baseNow)
	restore := func(context.Context, string) error { return nil }
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: restore}); err != nil {
		t.Fatalf("正常登记应该成功：%v", err)
	}
	if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: restore}); !errs.Is(err, errs.CoreConflict) {
		t.Fatalf("重复登记应该返回 core.conflict：%v", err)
	}
	for _, name := range []string{"", " firewall", "fire wall", "edge\n"} {
		if err := h.g.RegisterKind(Kind{Name: name, Restore: restore}); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("名字 %q 应该返回 core.invalid_argument：%v", name, err)
		}
	}
	if err := h.g.RegisterKind(Kind{Name: "edge"}); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("没有恢复函数应该返回 core.invalid_argument：%v", err)
	}
	if _, ok := h.g.kind("edge"); ok {
		t.Fatal("登记失败的类型不应该留下")
	}
}

func TestReasonTimeout(t *testing.T) {
	if got := reasonTimeout(30 * time.Second); got != "30 秒内没有确认，已自动恢复" {
		t.Fatalf("原因文字不对：%q", got)
	}
	if got := reasonTimeout(60 * time.Second); got != "60 秒内没有确认，已自动恢复" {
		t.Fatalf("原因文字不对：%q", got)
	}
}

func TestTokenHash(t *testing.T) {
	a := tokenHash("FAKE_SECRET_token_a")
	if len(a) != 64 || a == tokenHash("FAKE_SECRET_token_b") || a != tokenHash("FAKE_SECRET_token_a") {
		t.Fatalf("指纹应该是 64 位十六进制、同输入同输出、不同输入不同输出：%q", a)
	}
}

func TestResumedTimeout(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want time.Duration
	}{
		{0, MinTimeout},
		{45 * time.Second, 45 * time.Second},
		{30*time.Second + 400*time.Millisecond, 30 * time.Second},
		{5 * time.Minute, MaxTimeout},
	}
	for _, c := range cases {
		r := row{created: baseNow, deadline: baseNow.Add(c.d)}
		if got := resumedTimeout(r); got != c.want {
			t.Fatalf("间隔 %v 推算出 %v，应为 %v", c.d, got, c.want)
		}
	}
}
