package guard

import (
	"context"
	"errors"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// runRestore 执行恢复函数：不跟随调用方的取消（网页断开了也必须恢复），最多等 restoreLimit；
// 超时后恢复函数可能还在后台跑，返回的通道在它真正退出时关闭。
func (g *Guard) runRestore(ctx context.Context, restore func(ctx context.Context, snapshot string) error, snapshot string) (<-chan struct{}, error) {
	return callLimited(context.WithoutCancel(ctx), g.restoreLimit, func(c context.Context) error { return restore(c, snapshot) })
}

// restoreFailReason 把恢复失败的原因归成固定文字，写进数据库时不带回调返回的原文。
func restoreFailReason(err error) string {
	var p *panicError
	switch {
	case errors.As(err, &p):
		return reasonRestorePanic
	case errors.Is(err, errTooSlow):
		return reasonRestoreSlow
	}
	return reasonRestoreError
}

// release 把改动从内存里移走并停掉倒计时。只移走自己：同类型可能已经换成了新的改动。
func (g *Guard) release(e *entry) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active[e.kind] == e {
		delete(g.active, e.kind)
	}
	if e.timer != nil {
		e.timer.Stop()
	}
}

// releaseAfter 等回调真正退出后再放开这个类型（G2）。恢复超时时恢复函数可能还在后台跑，
// 这期间要是放进一个新改动，旧快照晚到一步就会把新改动覆盖掉，所以在它退出前同类型的 Begin 一律返回 guard.busy。
func (g *Guard) releaseAfter(e *entry, exited <-chan struct{}) {
	go func() {
		<-exited
		g.release(e)
	}()
}

// revert 恢复改前快照，记 reverted 并推送 guard.reverted。调用方必须已经把 e 抢到 stateReverting。
// 数据库状态最后才改：恢复到一半面板崩了，记录仍是 pending，重启后会再恢复一次（恢复函数要能重复执行）。
func (g *Guard) revert(ctx context.Context, e *entry, reason string) error {
	ctx = context.WithoutCancel(ctx)
	exited, err := g.runRestore(ctx, e.restore, e.snapshot)
	if err != nil {
		var wait <-chan struct{}
		if errors.Is(err, errTooSlow) {
			wait = exited
		}
		return g.fail(ctx, e, restoreFailReason(err), err, wait)
	}
	g.recordReverted(ctx, e, reason)
	g.release(e)
	g.logger.Info("危险改动已恢复原来的设置", "kind", e.kind, "id", e.id, "reason", reason)
	g.hub.GuardReverted(e.kind, reason)
	return nil
}

// recordReverted 把已恢复的改动记成 reverted（G4）。写库出错时设置其实已经恢复了，只是库里还是 pending：
// 放着不管，这个类型到重启前都被部分唯一索引占着（Begin 返回 guard.busy），所以后台隔一会儿再试。
func (g *Guard) recordReverted(ctx context.Context, e *entry, reason string) {
	ok, err := g.markFinal(ctx, e.id, StatusReverted, reason, g.now())
	if err == nil {
		if !ok {
			g.logger.Error("已恢复原来的设置，但库里这条记录已不是 pending，没有改它", "kind", e.kind, "id", e.id)
		}
		return
	}
	g.logger.Error("已恢复原来的设置，但没能记成 reverted，稍后重试", "kind", e.kind, "id", e.id, "error", redactErr(err))
	g.retryReverted(e.kind, e.id, reason, 0)
}

// retryReverted 安排第 attempt+1 次重试写库；次数用完推送 alert。库里仍是 pending，面板重启后会再恢复一次，Restore 能重复执行，所以不危险，
// 但人得知道硬盘或数据库出了问题。
func (g *Guard) retryReverted(kind string, id int64, reason string, attempt int) {
	if attempt >= len(finalRetryDelays) {
		g.logger.Error("多次重试仍没能把状态记成 reverted", "kind", kind, "id", id, "attempts", attempt)
		g.hub.Alert(AlertRecordMessage)
		return
	}
	g.retryAfter(finalRetryDelays[attempt], func() {
		ok, err := g.markFinal(context.Background(), id, StatusReverted, reason, g.now())
		if err != nil {
			g.logger.Error("重试记 reverted 仍失败", "kind", kind, "id", id, "attempt", attempt+1, "error", redactErr(err))
			g.retryReverted(kind, id, reason, attempt+1)
			return
		}
		g.logger.Info("重试后已把状态记成 reverted", "kind", kind, "id", id, "changed", ok)
	})
}

// fail 记 failed、推送 alert，返回 guard.restore_failed。没能自动恢复就只能靠人用 SSH 自救，所以提醒必须发出去。
// wait 不为空时（恢复超时），等恢复函数真正退出才放开这个类型。
// cause 可能带着配置原文或秘密，只经打码写进日志，不包装进返回值（G6）。
func (g *Guard) fail(ctx context.Context, e *entry, reason string, cause error, wait <-chan struct{}) error {
	ok, err := g.markFinal(context.WithoutCancel(ctx), e.id, StatusFailed, reason, g.now())
	if wait != nil {
		g.releaseAfter(e, wait)
	} else {
		g.release(e)
	}
	if err != nil || !ok {
		g.logger.Error("没能把状态记成 failed", "kind", e.kind, "id", e.id, "error", redactErr(err))
	}
	g.logger.Error("自动恢复失败，需要手动处理", "kind", e.kind, "id", e.id, "reason", reason, "error", redactErr(cause))
	g.hub.Alert(AlertMessage)
	return errs.New(errs.GuardRestoreFailed, "", "").WithDetail("kind=" + e.kind + "；step=restore")
}

// expire 是倒计时到点的回调：抢到改动后恢复。已被确认或已在恢复的，什么也不做。
func (g *Guard) expire(e *entry) {
	g.mu.Lock()
	if g.active[e.kind] != e || e.state != statePending {
		g.mu.Unlock()
		return
	}
	e.state = stateReverting
	g.mu.Unlock()
	// 失败已经记进数据库、写了日志并推送了 alert，这里没有调用方可以返回。
	_ = g.revert(context.Background(), e, reasonTimeout(e.timeout))
}
