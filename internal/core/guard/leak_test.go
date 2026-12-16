package guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// g6Secret 是回调错误里带的假秘密：模拟一个写得不规矩的回调，把配置原文拼进了错误。
const g6Secret = "FAKE_SECRET_g6_callback_value"

var errWithSecret = errors.New("cannot write /etc/xray/config.json: password=" + g6Secret)

// mustNotLeak 检查返回给调用方的错误里没有回调的原始错误（G6）：Error()、原始 Detail、Unwrap 链、ToPublic 都要查；
// Detail 只写类型和步骤名；原始错误经打码写进了日志。
func mustNotLeak(t *testing.T, h *harness, err error, step string) {
	t.Helper()
	if err == nil {
		t.Fatal("应该返回错误")
	}
	mustNotContain(t, "Error()", err.Error(), g6Secret)
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("应该是统一错误：%v", err)
	}
	mustNotContain(t, "Detail", e.Detail, g6Secret)
	mustNotContain(t, "Detail", e.Detail, "cannot write")
	if !strings.Contains(e.Detail, "kind=firewall") || !strings.Contains(e.Detail, "step="+step) {
		t.Fatalf("Detail 应该只写类型和步骤名：%q", e.Detail)
	}
	if errors.Is(err, errWithSecret) {
		t.Fatal("回调的原始错误不应该被包装进返回值")
	}
	for x := err; x != nil; x = errors.Unwrap(x) {
		mustNotContain(t, "Unwrap 链", x.Error(), g6Secret)
		mustNotContain(t, "Unwrap 链", x.Error(), "cannot write")
	}
	pub := errs.ToPublic(err)
	mustNotContain(t, "ToPublic", pub.Code+pub.What+pub.Fix, g6Secret)
	logs := h.logs.String()
	mustNotContain(t, "日志", logs, g6Secret)
	if !strings.Contains(logs, "cannot write /etc/xray/config.json") {
		t.Fatalf("原始错误应该经打码写进日志：%s", logs)
	}
}

func TestCallbackErrorsNotLeaked(t *testing.T) {
	secret.RegisterRedact(g6Secret)
	ctx := context.Background()
	t.Run("apply", func(t *testing.T) {
		h := newHarness(t, openDB(t), baseNow)
		fw := h.register(t, "firewall")
		s := spec("firewall", fw, "x")
		s.Apply = func(context.Context) error { return errWithSecret }
		_, err := h.g.Begin(ctx, s)
		mustCode(t, err, errs.GuardApplyFailed)
		mustNotLeak(t, h, err, "apply")
	})
	t.Run("selfcheck", func(t *testing.T) {
		h := newHarness(t, openDB(t), baseNow)
		fw := h.register(t, "firewall")
		s := spec("firewall", fw, "x")
		s.SelfCheck = func(context.Context) error { return errWithSecret }
		_, err := h.g.Begin(ctx, s)
		mustCode(t, err, errs.GuardSelfcheckFailed)
		mustNotLeak(t, h, err, "selfcheck")
	})
	t.Run("restore", func(t *testing.T) {
		h := newHarness(t, openDB(t), baseNow)
		restore := func(context.Context, string) error { return errWithSecret }
		if err := h.g.RegisterKind(Kind{Name: "firewall", Restore: restore}); err != nil {
			t.Fatal(err)
		}
		p := h.begin(t, spec("firewall", &fakeFirewall{rules: fakeSnapshot}, "x"))
		err := h.g.RevertNow(ctx, p.Token)
		mustCode(t, err, errs.GuardRestoreFailed)
		mustNotLeak(t, h, err, "restore")
	})
	t.Run("persist", func(t *testing.T) {
		h := newHarness(t, openDB(t), baseNow)
		fw := h.register(t, "firewall")
		s := spec("firewall", fw, "x")
		s.Persist = func(context.Context) error { return errWithSecret }
		p := h.begin(t, s)
		err := h.g.Confirm(ctx, p.Token)
		mustCode(t, err, errs.GuardPersistFailed)
		mustNotLeak(t, h, err, "persist")
	})
}

// TestPendingMasksToken：打印、写日志时令牌一律显示为 ******（A4）。这里的令牌没登记打码，靠的只是 String 和 LogValue。
func TestPendingMasksToken(t *testing.T) {
	token := "FAKE_SECRET_pending_" + strings.Repeat("ab", 22)
	p := Pending{Kind: "firewall", Token: token, Deadline: baseNow}
	for _, s := range []string{p.String(), fmt.Sprint(p), fmt.Sprintf("%v", p), fmt.Sprintf("%+v", p), fmt.Sprintf("%v", &p)} {
		mustNotContain(t, "打印", s, token)
		if !strings.Contains(s, secret.Mask) || !strings.Contains(s, "firewall") || !strings.Contains(s, "2026-12-16T01:20:00Z") {
			t.Fatalf("打印内容不对：%s", s)
		}
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("危险改动", "pending", p)
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("危险改动", "pending", p)
	mustNotContain(t, "日志", buf.String(), token)
	if strings.Count(buf.String(), secret.Mask) != 2 || !strings.Contains(buf.String(), "firewall") {
		t.Fatalf("日志里令牌应该显示为 ******：%s", buf.String())
	}
	if s := (Pending{Kind: "edge"}).String(); strings.Contains(s, secret.Mask) {
		t.Fatalf("没有令牌时不应该显示打码：%s", s)
	}
}
