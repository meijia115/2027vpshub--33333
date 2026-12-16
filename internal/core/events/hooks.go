package events

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// 4 个标准钩子（02 号第七节）。只允许这 4 个名字，防止各模块私下发明新钩子、绕开登记接口。
const (
	HookCertRenewed        = "cert.renewed"
	HookSiteBeforeDelete   = "site.before_delete"
	HookAppBeforeUninstall = "app.before_uninstall"
	HookAppAfterUninstall  = "app.after_uninstall"
)

// HookTimeout 是每个处理函数单独的时间上限，免得一个模块卡住拖死删除、卸载等操作。
const HookTimeout = 30 * time.Second

// HookFunc 是钩子处理函数。data 只放编号、域名、软件名这类普通信息，禁止放秘密。
type HookFunc func(ctx context.Context, data map[string]string) error

// knownHook 判断是不是 4 个标准钩子之一。
func knownHook(name string) bool {
	switch name {
	case HookCertRenewed, HookSiteBeforeDelete, HookAppBeforeUninstall, HookAppAfterUninstall:
		return true
	}
	return false
}

// isBefore 判断是不是“操作前”钩子：这类钩子任一处理函数出错就要拦下整个操作。
func isBefore(name string) bool {
	return strings.Contains(name, ".before_")
}

// handler 是一个已登记的处理函数及其所属模块。
type handler struct {
	owner string
	fn    HookFunc
}

// Hooks 是进程内的事件钩子登记表。
type Hooks struct {
	mu       sync.RWMutex
	handlers map[string][]handler
	logger   *slog.Logger
	timeout  time.Duration
}

// NewHooks 创建钩子登记表；logger 为空时用 slog.Default()。
func NewHooks(logger *slog.Logger) *Hooks {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hooks{handlers: map[string][]handler{}, logger: logger, timeout: HookTimeout}
}

// unknownHook 生成“没有登记的钩子”错误。
func unknownHook(name string) error {
	return errs.New(errs.EventsUnknownHook, "", "").WithDetail("hook=" + name)
}

// On 登记一个处理函数。name 只能是 4 个标准钩子之一，否则返回 events.unknown_hook；
// owner 是登记的模块名（出错时告诉用户是哪个模块），不能为空，fn 不能为空。
func (h *Hooks) On(name, owner string, fn HookFunc) error {
	if !knownHook(name) {
		return unknownHook(name)
	}
	if strings.TrimSpace(owner) == "" || fn == nil {
		return errs.New(errs.CoreInvalidArgument, "登记事件钩子时缺少模块名或处理函数", "请把日志发给我")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.handlers[name] = append(h.handlers[name], handler{owner: owner, fn: fn})
	return nil
}

// Emit 按登记顺序依次调用处理函数。
// 名字带 before_ 的钩子：任一处理函数出错就停下，返回 events.hook_rejected（里面包着出错模块的统一错误）；
// 其他钩子：全部调用，出错只写日志（打码），返回 nil。
func (h *Hooks) Emit(ctx context.Context, name string, data map[string]string) error {
	if !knownHook(name) {
		return unknownHook(name)
	}
	// 复制一份再调用：处理函数里可能再登记钩子，不能拿着锁调用。
	h.mu.RLock()
	list := append([]handler(nil), h.handlers[name]...)
	h.mu.RUnlock()
	before := isBefore(name)
	for _, hd := range list {
		err := h.call(ctx, hd, data)
		if err == nil {
			continue
		}
		h.logger.Warn("事件钩子处理失败", "hook", name, "owner", secret.Redact(hd.owner), "error", secret.Redact(err.Error()))
		if before {
			return rejected(hd.owner, err)
		}
	}
	return nil
}

// rejected 生成 events.hook_rejected，说明里写清是哪个模块、为什么不同意，并保留原错误供 errors.As 查看。
func rejected(owner string, err error) error {
	p := errs.ToPublic(err)
	what := "模块 " + owner + " 不同意这次操作：" + p.What
	return errs.Wrap(err, errs.EventsHookRejected, what, p.Fix)
}

// call 调用一个处理函数：单独限时，并兜住 panic（当作这个处理函数出错，03 号第三节第 6 条）。
// 超时后不再等它；处理函数如果不理会 ctx，它的协程会继续跑完，但结果会被丢弃。
func (h *Hooks) call(ctx context.Context, hd handler, data map[string]string) error {
	// 上层已经取消（例如网页断开）就不再调用：取消和处理完成同时发生时结果不确定，先判断更稳。
	if err := ctx.Err(); err != nil {
		return errs.Wrap(err, errs.CoreCanceled, "", "")
	}
	cctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	// 每个处理函数拿到自己的副本，免得一个模块改了 data 影响后面的模块。
	own := maps.Clone(data)
	if own == nil {
		own = map[string]string{}
	}
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- errs.New(errs.CoreInternal, "", "").WithDetail(fmt.Sprintf("钩子处理函数崩溃：%v", r))
			}
		}()
		done <- hd.fn(cctx, own)
	}()
	select {
	case err := <-done:
		return err
	case <-cctx.Done():
		if ctx.Err() != nil {
			return errs.Wrap(ctx.Err(), errs.CoreCanceled, "", "")
		}
		return errs.New(errs.CoreInternal, "模块 "+hd.owner+" 处理事件超时", "请把日志发给我").WithDetail(fmt.Sprintf("超过 %s 没有完成", h.timeout))
	}
}
