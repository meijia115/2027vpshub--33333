package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func newTestHooks(t *testing.T) (*Hooks, *lockedBuffer) {
	t.Helper()
	logger, buf := newTestLogger(t)
	return NewHooks(logger), buf
}

// record 返回一个把模块名记进 calls 的处理函数。
func record(calls *[]string, owner string, err error) HookFunc {
	return func(ctx context.Context, data map[string]string) error {
		*calls = append(*calls, owner)
		return err
	}
}

func TestNewHooksDefaultLogger(t *testing.T) {
	if h := NewHooks(nil); h.logger == nil || h.timeout != HookTimeout {
		t.Fatal("logger 为空时应该用 slog.Default()，时限应为 30 秒")
	}
}

func TestUnknownHookRejected(t *testing.T) {
	h, _ := newTestHooks(t)
	noop := func(ctx context.Context, data map[string]string) error { return nil }
	if err := h.On("site.after_create", "edge", noop); !errs.Is(err, errs.EventsUnknownHook) {
		t.Fatalf("On 未知名字应返回 events.unknown_hook：%v", err)
	}
	if err := h.Emit(context.Background(), "my.hook", nil); !errs.Is(err, errs.EventsUnknownHook) {
		t.Fatalf("Emit 未知名字应返回 events.unknown_hook：%v", err)
	}
}

func TestOnRejectsMissingOwnerOrFunc(t *testing.T) {
	h, _ := newTestHooks(t)
	noop := func(ctx context.Context, data map[string]string) error { return nil }
	if err := h.On(HookCertRenewed, " ", noop); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("模块名为空应返回 core.invalid_argument：%v", err)
	}
	if err := h.On(HookCertRenewed, "edge", nil); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("处理函数为空应返回 core.invalid_argument：%v", err)
	}
}

func TestEmitCallsInOrderWithOwnData(t *testing.T) {
	h, _ := newTestHooks(t)
	var calls []string
	var seen []string
	mutate := func(ctx context.Context, data map[string]string) error {
		seen = append(seen, data["domain"])
		data["domain"] = "changed"
		return nil
	}
	for _, owner := range []string{"edge", "backup"} {
		if err := h.On(HookCertRenewed, owner, record(&calls, owner, nil)); err != nil {
			t.Fatal(err)
		}
		if err := h.On(HookCertRenewed, owner+"-m", mutate); err != nil {
			t.Fatal(err)
		}
	}
	data := map[string]string{"domain": "example.com"}
	if err := h.Emit(context.Background(), HookCertRenewed, data); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] != "edge" || calls[1] != "backup" {
		t.Fatalf("应按登记顺序调用：%v", calls)
	}
	if len(seen) != 2 || seen[1] != "example.com" || data["domain"] != "example.com" {
		t.Fatalf("每个处理函数应拿到自己的副本：%v %v", seen, data)
	}
	if err := h.Emit(context.Background(), HookAppAfterUninstall, nil); err != nil {
		t.Fatalf("没有处理函数时应返回 nil：%v", err)
	}
}

func TestBeforeHookStopsOnFirstError(t *testing.T) {
	for _, name := range []string{HookSiteBeforeDelete, HookAppBeforeUninstall} {
		h, buf := newTestHooks(t)
		var calls []string
		reason := errs.New(errs.CoreConflict, "还有 2 个节点在用这个网站", "先删除节点")
		_ = h.On(name, "edge", record(&calls, "edge", nil))
		_ = h.On(name, "proxy", record(&calls, "proxy", reason))
		_ = h.On(name, "backup", record(&calls, "backup", nil))
		err := h.Emit(context.Background(), name, map[string]string{"site": "example.com"})
		if !errs.Is(err, errs.EventsHookRejected) {
			t.Fatalf("%s 应返回 events.hook_rejected：%v", name, err)
		}
		if !errs.Is(err, errs.CoreConflict) {
			t.Fatalf("应保留出错模块的统一错误：%v", err)
		}
		p := errs.ToPublic(err)
		mustContain(t, p.What, "proxy")
		mustContain(t, p.What, "还有 2 个节点")
		if p.Fix != "先删除节点" {
			t.Fatalf("应带上出错模块的处理办法：%+v", p)
		}
		if len(calls) != 2 || calls[1] != "proxy" {
			t.Fatalf("出错后后面的不应再调用：%v", calls)
		}
		mustContain(t, buf.String(), "事件钩子处理失败")
	}
}

func TestAfterHookErrorDoesNotStopOthers(t *testing.T) {
	for _, name := range []string{HookCertRenewed, HookAppAfterUninstall} {
		h, buf := newTestHooks(t)
		var calls []string
		_ = h.On(name, "edge", record(&calls, "edge", errors.New("reload failed")))
		_ = h.On(name, "backup", record(&calls, "backup", nil))
		if err := h.Emit(context.Background(), name, nil); err != nil {
			t.Fatalf("%s 出错应只写日志，返回 nil：%v", name, err)
		}
		if len(calls) != 2 {
			t.Fatalf("出错不应影响其他处理函数：%v", calls)
		}
		mustContain(t, buf.String(), "reload failed")
	}
}

func TestPanicIsCaught(t *testing.T) {
	h, buf := newTestHooks(t)
	_ = h.On(HookAppBeforeUninstall, "boom", func(ctx context.Context, data map[string]string) error {
		panic("something broke")
	})
	err := h.Emit(context.Background(), HookAppBeforeUninstall, nil)
	if !errs.Is(err, errs.EventsHookRejected) || !errs.Is(err, errs.CoreInternal) {
		t.Fatalf("panic 应当作出错：%v", err)
	}
	mustContain(t, buf.String(), "something broke")
}

func TestHandlerTimeout(t *testing.T) {
	h, _ := newTestHooks(t)
	h.timeout = 50 * time.Millisecond
	// 处理函数一直卡住、不理会 ctx，直到测试结束才放行，模拟真正卡死的模块。
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	stuck := func(ctx context.Context, data map[string]string) error {
		<-block
		return nil
	}
	var calls []string
	_ = h.On(HookCertRenewed, "slow", stuck)
	_ = h.On(HookCertRenewed, "next", record(&calls, "next", nil))
	start := time.Now()
	if err := h.Emit(context.Background(), HookCertRenewed, nil); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second || len(calls) != 1 {
		t.Fatalf("超时后应继续调用后面的：%v", calls)
	}
	_ = h.On(HookSiteBeforeDelete, "slow", stuck)
	err := h.Emit(context.Background(), HookSiteBeforeDelete, nil)
	if !errs.Is(err, errs.EventsHookRejected) || !errs.Is(err, errs.CoreInternal) {
		t.Fatalf("before_ 超时应被拒绝：%v", err)
	}
	mustContain(t, errs.ToPublic(err).What, "超时")
}

func TestEmitCanceledContext(t *testing.T) {
	h, _ := newTestHooks(t)
	var calls []string
	_ = h.On(HookSiteBeforeDelete, "edge", record(&calls, "edge", nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := h.Emit(ctx, HookSiteBeforeDelete, nil)
	if !errs.Is(err, errs.EventsHookRejected) || !errs.Is(err, errs.CoreCanceled) {
		t.Fatalf("上层取消应返回 core.canceled：%v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("已取消时不应再调用处理函数：%v", calls)
	}
}
