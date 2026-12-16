package guard

import (
	"context"
	"errors"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// busyError 是“同类型上一个改动还没结束”的错误。
func busyError(kind string) error {
	return errs.New(errs.GuardBusy, "", "").WithDetail("kind=" + kind)
}

// Begin 执行一次危险改动，返回一次性确认令牌和截止时间。顺序固定，不能调换（改到一半断电也能恢复的关键）：
// （1）检查参数、类型已登记、这个类型没有正在进行的改动；
// （2）先存档再动手：生成令牌，快照加密，写一行 pending，截止时间先写成“现在”；
// （3）执行 Apply（最多 60 秒），失败、panic、超时就恢复并返回 guard.apply_failed；
// （4）执行 SelfCheck（最多 30 秒），失败、panic、超时就恢复并返回 guard.selfcheck_failed；
// 超时的回调可能还在后台跑、之后才把改动写回去，所以超时时先恢复一次但不放开类型，
// 等回调真正结束后再恢复一次、记最终状态，然后才放开（见 abortSlow）；
// （5）把截止时间改成“现在 + 超时”，启动倒计时，推送 guard.pending；
// （6）倒计时到点没有确认就自动恢复（见 expire）。
//
// 恢复本身失败时返回 guard.restore_failed（比原来的失败更要紧：需要人去 SSH 处理）。
// 回调返回的错误不包装进返回值，只经打码写进日志：它们可能带着配置原文或秘密。
func (g *Guard) Begin(ctx context.Context, spec Spec) (Pending, error) {
	// 第 1 步：检查。
	timeout := spec.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	if timeout < MinTimeout || timeout > MaxTimeout {
		return Pending{}, errs.New(errs.CoreInvalidArgument, "确认等待时间只能是 30～60 秒", "").WithDetail("timeout=" + timeout.String())
	}
	if spec.Apply == nil {
		return Pending{}, errs.New(errs.CoreInvalidArgument, "危险改动没有提供应用函数", "").WithDetail("kind=" + spec.Kind)
	}
	if spec.Snapshot == "" {
		// 空快照什么也恢复不出来：真出事时等于没有退路，宁可不改。
		return Pending{}, errs.New(errs.CoreInvalidArgument, "危险改动没有提供改前快照", "").WithDetail("kind=" + spec.Kind)
	}
	e, err := g.claim(spec, timeout)
	if err != nil {
		return Pending{}, err
	}

	// 第 2 步：先存档，再动手。
	token, err := g.archive(ctx, e)
	if err != nil {
		g.release(e)
		return Pending{}, err
	}
	// 从这里起已经要动手了，数据库写入和恢复都不跟随调用方的取消，避免“改了却没记下”。
	wctx := context.WithoutCancel(ctx)

	// 第 3 步：应用。超时也按失败恢复；Apply 可能还在后台跑，等它真正结束（exited 关闭）后还会再恢复一次。
	if exited, err := callLimited(ctx, g.applyLimit, spec.Apply); err != nil {
		return Pending{}, g.abort(wctx, e, reasonApplyFailed, errs.GuardApplyFailed, "apply", err, exited)
	}

	// 第 4 步：自检。
	if spec.SelfCheck != nil {
		if exited, err := callLimited(ctx, g.selfCheckLimit, spec.SelfCheck); err != nil {
			return Pending{}, g.abort(wctx, e, reasonSelfcheck, errs.GuardSelfcheckFailed, "selfcheck", err, exited)
		}
	}

	// 第 5 步：截止时间改成“现在 + 超时”，然后才开始倒计时。
	// 截止时间截到整秒：库里存的 RFC 3339 只有整秒，内存和库里必须一致，确认时才不会一边算过期一边算没过期。
	now := g.now()
	deadline := now.Add(timeout).Truncate(time.Second)
	if ok, err := g.setDeadline(wctx, e.id, deadline, now); err != nil || !ok {
		// 截止时间没写进去，库里还是“现在”，面板一重启就会恢复；与其留着一个记不住的倒计时，不如现在就恢复。
		if rerr := g.revertOwned(wctx, e, reasonDeadlineFailed); rerr != nil {
			return Pending{}, rerr
		}
		return Pending{}, errs.New(errs.GuardApplyFailed, reasonDeadlineFailed, "").WithErr(err).WithDetail("kind=" + e.kind)
	}
	g.mu.Lock()
	e.deadline = deadline
	e.state = statePending
	// 回调里要拿同一把锁，所以即使计时器马上到点，也要等这里放锁、timer 字段写好以后才会执行。
	e.timer = g.afterFunc(deadline.Sub(now), func() { g.expire(e) })
	g.mu.Unlock()
	seconds := int(timeout / time.Second)
	g.logger.Info("危险改动已生效，等待确认", "kind", e.kind, "id", e.id, "seconds", seconds)
	g.hub.GuardPending(e.kind, seconds)
	return Pending{Kind: e.kind, Token: token, Deadline: deadline}, nil
}

// claim 是第 1 步的后半：在同一把锁里查“正忙”、查类型、选落盘函数并占住这个类型，中间不会被别的 Begin 插进来。
// 先查正忙：Resume 挂起、还没登记的类型这时返回 guard.busy，比 guard.unknown_kind 更贴切。
func (g *Guard) claim(spec Spec, timeout time.Duration) (*entry, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, busy := g.active[spec.Kind]; busy {
		return nil, busyError(spec.Kind)
	}
	k, ok := g.kinds[spec.Kind]
	if !ok {
		return nil, errs.New(errs.GuardUnknownKind, "", "").WithDetail("kind=" + spec.Kind)
	}
	// 只有 Spec.Persist 没有 Kind.Persist：面板重启后才确认时就没有函数可落盘了，确认会“成功”却没保存，所以一开始就拒绝。
	if spec.Persist != nil && k.Persist == nil {
		return nil, errs.New(errs.CoreInvalidArgument, "危险改动类型没有提供重启后也能用的保存函数", "").WithDetail("kind=" + spec.Kind)
	}
	persist := spec.Persist
	if persist == nil {
		persist = k.Persist
	}
	e := &entry{kind: spec.Kind, snapshot: spec.Snapshot, timeout: timeout, state: stateApplying, restore: k.Restore, persist: persist}
	// 先在内存里占住这个类型，第 2～5 步期间同类型的第二个 Begin 也会被挡住。
	g.active[spec.Kind] = e
	return e, nil
}

// archive 是 Begin 第 2 步：生成令牌、加密快照、写一行 pending（截止时间 = 现在）。
// 令牌原文登记到打码表，库里只存指纹；快照只以密文落库。
func (g *Guard) archive(ctx context.Context, e *entry) (string, error) {
	token, err := secret.RandomHex(TokenBytes)
	if err != nil {
		return "", err
	}
	secret.RegisterRedact(token)
	hash := tokenHash(token)
	enc, err := g.db.Encrypt(e.snapshot)
	if err != nil {
		// 不把快照放进错误详情：它可能含秘密。
		return "", errs.Wrap(err, errs.CoreInternal, "改前快照没能加密保存，改动没有执行", "")
	}
	id, err := g.insertPending(ctx, hash, e.kind, enc, g.now())
	if err != nil {
		// 部分唯一索引挡住了：库里已有同类型的 pending（例如重启后还没 Resume）。这时什么都还没改，可以放心返回。
		if g.hasPending(context.WithoutCancel(ctx), e.kind) {
			return "", busyError(e.kind)
		}
		return "", err
	}
	g.mu.Lock()
	e.id = id
	e.tokenHash = hash
	// 自己写的行记为“已处理”：之后再调 Resume 也不会把它当成重启前留下的行再接管一次。
	g.seen[id] = true
	g.mu.Unlock()
	return token, nil
}

// abort 是第 3、4 步失败后的收尾：原始错误只经打码写进日志，返回给调用方的统一错误只带类型和步骤名。
// 恢复本身也失败时返回更要紧的 guard.restore_failed。
// 回调普通失败（返回错误、panic）时它已经结束，恢复一次即放开类型；超时（errTooSlow）交给 abortSlow。
func (g *Guard) abort(ctx context.Context, e *entry, reason, code, step string, cause error, exited <-chan struct{}) error {
	g.logger.Warn("危险改动没通过，正在恢复原来的设置", "kind", e.kind, "id", e.id, "step", step, "error", redactErr(cause))
	if errors.Is(cause, errTooSlow) {
		return g.abortSlow(ctx, e, reason, code, step, exited)
	}
	if rerr := g.revertOwned(ctx, e, reason); rerr != nil {
		return rerr
	}
	return errs.New(code, "", "").WithDetail("kind=" + e.kind + "；step=" + step)
}

// abortSlow 处理 Apply 或 SelfCheck 超时：回调可能还在后台跑，之后才把改动写回去，
// 这时既没有倒计时、类型又已放开的话，改动就永久生效了，可能失联。所以：
// 先恢复一次，让连接尽快回来，但不写数据库、不放开类型（Begin 返回 guard.busy，Active 返回 true）；
// 后台等回调真正结束、第一次恢复也退出后，再恢复一次（restoreAgain），数据库只在那里记一次最终状态。
// 期间库里一直是 pending：面板这时崩了，重启后也会再恢复一次。
func (g *Guard) abortSlow(ctx context.Context, e *entry, reason, code, step string, exited <-chan struct{}) error {
	g.mu.Lock()
	e.state = stateReverting
	g.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	first, err := g.runRestore(ctx, e.restore, e.snapshot)
	go g.restoreAgain(ctx, e, reason, step, exited, first)
	if err == nil {
		return errs.New(code, "", "").WithDetail("kind=" + e.kind + "；step=" + step)
	}
	// 第一次恢复就失败了：人现在可能已经连不上，马上提醒；最终状态以第二次恢复的结果为准，到时再记。
	g.logger.Error("回调超时后的第一次恢复失败，等回调结束后会再恢复一次", "kind", e.kind, "id", e.id,
		"reason", restoreFailReason(err), "error", redactErr(err))
	g.hub.Alert(AlertMessage)
	return errs.New(errs.GuardRestoreFailed, "", "").WithDetail("kind=" + e.kind + "；step=restore")
}

// restoreAgain 等超时的回调真正结束（exited 关闭）、第一次恢复也退出（first 关闭）后，再恢复一次，然后才放开类型。
// 用的是 revert：不跟随调用方取消、最多 restoreLimit、兜住 panic；成功记 reverted 并推送 guard.reverted，
// 失败记 failed 并推送 alert；恢复超时则等恢复函数退出才放开类型（G2）。这是这一行唯一一次写最终状态。
func (g *Guard) restoreAgain(ctx context.Context, e *entry, reason, step string, exited, first <-chan struct{}) {
	<-exited
	<-first
	g.logger.Info("超时的回调已经结束，再恢复一次原来的设置", "kind", e.kind, "id", e.id, "step", step)
	_ = g.revert(ctx, e, reason)
}

// revertOwned 恢复一个 Begin 自己还握着（stateApplying）的改动。此时 Confirm、RevertNow、倒计时都抢不到它。
func (g *Guard) revertOwned(ctx context.Context, e *entry, reason string) error {
	g.mu.Lock()
	e.state = stateReverting
	g.mu.Unlock()
	return g.revert(ctx, e, reason)
}
