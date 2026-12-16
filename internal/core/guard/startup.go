package guard

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// 启动时对一个挂起的 pending 行要做的事：在锁里定好，到锁外再做（锁里不碰数据库、不调回调）。
const (
	actNone = iota
	actCountdown
	actExpired
	actDecryptFailed
	actUnknown
)

// work 是锁里取出来、要在锁外处理的一个类型：e 是挂起的 pending 行（可能为空），unsaved 是“已确认、待落盘”的行。
type work struct {
	kind    Kind
	e       *entry
	act     int
	left    time.Duration
	unsaved []int64
}

// RegisterKind 登记一种危险改动。名字为空、含空白或 Restore 为空返回 core.invalid_argument，重复登记返回 core.conflict。
// 登记时立刻处理 Resume 挂起的这个类型的行：已过截止时间的马上恢复（RegisterKind 等恢复做完才返回，最多 RestoreLimit），
// 没过的按剩余时间接着倒计时；“已确认、待落盘”的补调 Kind.Persist。这些处理失败只记日志、推送 alert，
// 不影响登记本身，也不阻止面板启动。
func (g *Guard) RegisterKind(k Kind) error {
	if k.Name == "" || strings.TrimSpace(k.Name) != k.Name || strings.ContainsAny(k.Name, " \t\r\n") {
		return errs.New(errs.CoreInvalidArgument, "危险改动类型的名字不对", "").WithDetail("kind=" + k.Name)
	}
	if k.Restore == nil {
		return errs.New(errs.CoreInvalidArgument, "危险改动类型没有提供恢复函数", "").WithDetail("kind=" + k.Name)
	}
	g.mu.Lock()
	if _, ok := g.kinds[k.Name]; ok {
		g.mu.Unlock()
		return errs.New(errs.CoreConflict, "这个危险改动类型已经登记过了", "").WithDetail("kind=" + k.Name)
	}
	g.kinds[k.Name] = k
	// 登记和接管挂起的行在同一把锁里完成：中间不会有同类型的 Begin 插进来。
	w := g.takeLocked(k, g.now())
	g.mu.Unlock()
	g.runWork(context.Background(), w)
	return nil
}

// kind 取登记的类型。
func (g *Guard) kind(name string) (Kind, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	k, ok := g.kinds[name]
	return k, ok
}

// Seal 在启动流程最后调用（各模块都登记完、对外服务之前）。到这时还没登记的类型再也等不到恢复函数：
// 挂起的 pending 行记 failed、推送 alert；“待落盘”的行写原因、推送 alert。Seal 之后登记的类型照常可用，只是不会再有挂起的行。
// 有 pending 行只能记 failed 时返回 guard.restore_failed（Detail 写类型），调用方只记日志、不要因此退出。可以重复调用。
func (g *Guard) Seal(ctx context.Context) error {
	g.mu.Lock()
	g.sealed = true
	names := map[string]bool{}
	for name, e := range g.active {
		if e.state == stateHeld {
			names[name] = true
		}
	}
	for name := range g.unsaved {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	now := g.now()
	todo := make([]work, 0, len(sorted))
	for _, name := range sorted {
		if k, ok := g.kinds[name]; ok {
			// 正常走不到这里（登记时已经接管），留着是为了万一有遗漏也按已登记的类型处理，而不是误判失败。
			todo = append(todo, g.takeLocked(k, now))
		} else {
			todo = append(todo, g.sealLocked(name))
		}
	}
	g.mu.Unlock()
	var failed []string
	for _, w := range todo {
		if g.runWork(ctx, w) {
			failed = append(failed, w.kind.Name)
		}
	}
	if len(failed) > 0 {
		return errs.New(errs.GuardRestoreFailed, "", "").WithDetail("kind=" + strings.Join(failed, ","))
	}
	return nil
}

// takeLocked 接管某个已登记类型挂起的行，调用方必须持有 g.mu。截止时间按此刻的“现在”判断，
// 所以挂起期间过了截止时间的，登记时立刻恢复。剩余时间最多按 MaxTimeout 算（G3）：系统时间往回跳过的话，
// 库里的截止时间可能远在将来，不能让一个危险改动挂那么久没人管。挂起的行只能用 Kind.Persist：Begin 时的闭包已经没了。
func (g *Guard) takeLocked(k Kind, now time.Time) work {
	w := work{kind: k, unsaved: g.unsaved[k.Name]}
	delete(g.unsaved, k.Name)
	e, ok := g.active[k.Name]
	if !ok || e.state != stateHeld {
		return w
	}
	e.restore = k.Restore
	e.persist = k.Persist
	w.e = e
	switch {
	case e.decErr != nil:
		e.state = stateReverting
		w.act = actDecryptFailed
	case !now.Before(e.deadline):
		e.state = stateReverting
		w.act = actExpired
	default:
		w.left = e.deadline.Sub(now)
		if w.left > MaxTimeout {
			w.left = MaxTimeout
			e.deadline = now.Add(MaxTimeout)
		}
		e.state = statePending
		e.timer = g.afterFunc(w.left, func() { g.expire(e) })
		w.act = actCountdown
	}
	return w
}

// sealLocked 处理封口时仍没登记的类型，调用方必须持有 g.mu。挂起的 pending 行没有恢复函数可用，只能记 failed。
func (g *Guard) sealLocked(name string) work {
	w := work{kind: Kind{Name: name}, unsaved: g.unsaved[name]}
	delete(g.unsaved, name)
	if e, ok := g.active[name]; ok && e.state == stateHeld {
		e.state = stateReverting
		w.e = e
		w.act = actUnknown
	}
	return w
}

// runWork 在锁外执行启动时的处理，返回挂起的 pending 行是否没能恢复（Seal 用来决定返回值）。
// 恢复不跟随调用方的取消：启动流程被取消了，也要把该恢复的恢复掉。
func (g *Guard) runWork(ctx context.Context, w work) bool {
	ctx = context.WithoutCancel(ctx)
	failed := false
	if w.e != nil {
		switch w.act {
		case actUnknown:
			failed = true
			_ = g.fail(ctx, w.e, reasonUnknownKind, nil, nil)
		case actDecryptFailed:
			failed = true
			_ = g.fail(ctx, w.e, reasonDecryptFailed, w.e.decErr, nil)
		case actExpired:
			failed = g.revert(ctx, w.e, reasonResumeExpired) != nil
		case actCountdown:
			// 不足 1 秒的零头按 1 秒算，网页上不会出现“还剩 0 秒”却还能确认的情况。
			seconds := int(w.left / time.Second)
			if w.left%time.Second != 0 {
				seconds++
			}
			g.logger.Info("面板重启后继续等待确认", "kind", w.e.kind, "id", w.e.id, "seconds", seconds)
			g.hub.GuardPending(w.e.kind, seconds)
		}
	}
	if len(w.unsaved) > 0 {
		g.persistResumed(ctx, w.kind, w.unsaved)
	}
	return failed
}

// persistResumed 给重启前“已确认、待落盘”的行补调 Kind.Persist（S2）：确认写进库以后、保存以前面板崩了，
// 设置还在生效却没存下，服务器一重启就会回到原样。Persist 只依赖系统当前状态，补调一次就能把当前设置存下。
// 没有 Kind.Persist 或补调失败：reason 写固定原因、推送 alert，绝不当成已保存；也不阻止启动。
func (g *Guard) persistResumed(ctx context.Context, k Kind, ids []int64) {
	_, err := g.runPersist(ctx, k.Persist)
	reason := ""
	if err != nil {
		reason = reasonPersistFailed
		g.logger.Error("重启前已确认的改动没能补存到硬盘", "kind", k.Name, "rows", len(ids), "error", redactErr(err))
		g.hub.Alert(AlertPersistMessage)
	} else {
		g.logger.Info("已补存重启前确认的改动", "kind", k.Name, "rows", len(ids))
	}
	for _, id := range ids {
		if rerr := g.setReason(ctx, id, reason, g.now()); rerr != nil {
			g.logger.Error("没能更新待落盘标记", "kind", k.Name, "id", id, "error", redactErr(rerr))
		}
	}
}
