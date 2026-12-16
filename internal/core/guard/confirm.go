package guard

import (
	"context"
	"crypto/subtle"
	"errors"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// tokenInvalid 是令牌不对的统一错误：查不到、过期、已用过一律返回它，不告诉对方是哪一种。
func tokenInvalid() error {
	return errs.New(errs.GuardTokenInvalid, "", "")
}

// findLocked 按令牌指纹找内存里的改动，调用方必须持有 g.mu。
// 每个候选都做一次常量时间比较、而且不提前退出，避免从响应时间猜出指纹前缀。
func (g *Guard) findLocked(hash string) *entry {
	var found *entry
	for _, e := range g.active {
		if e.tokenHash != "" && subtle.ConstantTimeCompare([]byte(e.tokenHash), []byte(hash)) == 1 {
			found = e
		}
	}
	return found
}

// Confirm 确认保留一个改动：只有 pending 且没过截止时间才算数，一个令牌只能用一次。
// 成功时先停倒计时、改为 confirmed，再执行保存到硬盘（持久化只在确认后写，F2-08）：Spec.Persist 优先，否则 Kind.Persist；
// 重启后才确认的改动只有 Kind.Persist。保存失败、panic、超时返回 guard.persist_failed：改动保持生效、状态仍是 confirmed，
// 这是安全方向的失败。确认和保存都不跟随调用方的取消：你已经点了确认，网页断开也要记下、存好。
func (g *Guard) Confirm(ctx context.Context, token string) error {
	hash := tokenHash(token)
	g.mu.Lock()
	e := g.findLocked(hash)
	now := g.now()
	if e == nil || e.state != statePending || !now.Before(e.deadline) {
		g.mu.Unlock()
		return tokenInvalid()
	}
	// 在内存里抢到它：之后倒计时回调和“立即恢复”都会看到不是 pending 而放弃。
	e.state = stateConfirming
	if e.timer != nil {
		e.timer.Stop()
	}
	persist := e.persist
	g.mu.Unlock()

	wctx := context.WithoutCancel(ctx)
	// 需要保存的，在同一条 UPDATE 里把 reason 写成“待落盘”：确认写进库以后、保存以前面板崩了，
	// 重启后 Resume 能找到它、等类型登记时补调 Kind.Persist。不需要保存的直接清空 reason。
	mark := ""
	if persist != nil {
		mark = reasonUnsaved
	}
	ok, err := g.markConfirmed(wctx, e.id, hash, mark, now)
	if err != nil || !ok {
		// 库里没改成：不能当成已确认。放回 pending 并按剩余时间重新倒计时，到点照样恢复，绝不留下一个没人管的改动。
		g.rearm(e)
		if err != nil {
			return err
		}
		return tokenInvalid()
	}
	g.logger.Info("危险改动已确认保留", "kind", e.kind, "id", e.id)
	if persist == nil {
		g.release(e)
		return nil
	}

	// 保存做完才放开这个类型：Kind.Persist 保存的是“当前状态”，要是提前放开、新改动抢先生效，
	// 就会把还没确认的新改动存进硬盘。保存超时的，等它真正退出再放开。
	exited, perr := g.runPersist(wctx, persist)
	if errors.Is(perr, errTooSlow) {
		g.releaseAfter(e, exited)
	} else {
		g.release(e)
	}
	if perr != nil {
		if rerr := g.setReason(wctx, e.id, reasonPersistFailed, g.now()); rerr != nil {
			g.logger.Error("没能记下保存失败的原因", "kind", e.kind, "id", e.id, "error", redactErr(rerr))
		}
		g.logger.Error("确认后保存到硬盘失败", "kind", e.kind, "id", e.id, "error", redactErr(perr))
		// 回调的错误可能带着配置原文或秘密，不包装进返回值。
		return errs.New(errs.GuardPersistFailed, "", "").WithDetail("kind=" + e.kind + "；step=persist")
	}
	if rerr := g.setReason(wctx, e.id, "", g.now()); rerr != nil {
		// 已经存好了，只是“待落盘”标记没清掉：下次启动会再补存一次，Persist 只保存当前状态，重复执行没有坏处。
		g.logger.Error("已保存到硬盘，但没能清掉待落盘标记", "kind", e.kind, "id", e.id, "error", redactErr(rerr))
	}
	return nil
}

// rearm 把 Confirm 没写成功的改动放回 pending，按剩余时间重新倒计时（剩余为 0 时马上到点、马上恢复）。
func (g *Guard) rearm(e *entry) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active[e.kind] != e || e.state != stateConfirming {
		return
	}
	e.state = statePending
	d := e.deadline.Sub(g.now())
	if d < 0 {
		d = 0
	}
	e.timer = g.afterFunc(d, func() { g.expire(e) })
}

// RevertNow 是网页上的“立即恢复”：按令牌找到正在等确认的改动，马上恢复原来的设置。
// 令牌不对返回 guard.token_invalid；恢复失败返回 guard.restore_failed 并推送 alert。恢复不跟随调用方的取消。
func (g *Guard) RevertNow(ctx context.Context, token string) error {
	hash := tokenHash(token)
	g.mu.Lock()
	e := g.findLocked(hash)
	if e == nil || e.state != statePending {
		g.mu.Unlock()
		return tokenInvalid()
	}
	e.state = stateReverting
	if e.timer != nil {
		e.timer.Stop()
	}
	g.mu.Unlock()
	return g.revert(ctx, e, reasonManual)
}

// Active 返回某类型正在进行的改动（应用中、等确认、保存中、恢复中，以及重启后挂起等类型登记的），不含令牌。
// 给防火墙等模块“恢复期间锁住其他操作”用；应用中的改动截止时间为零值。
func (g *Guard) Active(ctx context.Context, kind string) (*Pending, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.active[kind]
	if !ok {
		return nil, false
	}
	return &Pending{Kind: e.kind, Deadline: e.deadline}, true
}
