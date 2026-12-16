package guard

import (
	"context"
	"time"
)

// Resume 在面板启动时调用（开库后、各模块登记前）：读出重启前留下的 pending 行和“已确认、待落盘”的行（项目主人 2026-12-16 拍板“接着倒计时”）。
// 已登记的类型马上处理；没登记的先挂起，等 RegisterKind 时再处理，不因“还没登记”就判失败：
// · 截止时间已过（包括“应用到一半面板崩了”，那时截止时间还是存档时的“现在”）→ 立刻恢复；
// · 没过 → 按剩余时间（最多 60 秒）继续倒计时，令牌仍然有效，网页还能确认；
// · 快照解不开 → 记 failed、推送 alert；
// · “已确认、待落盘” → 补调 Kind.Persist；
// · 到 Seal 时还没登记的类型 → 记 failed、推送 alert。
// 挂起期间这个类型的 Begin 返回 guard.busy，Active 返回 true。
//
// 同一行在本进程里只处理一次：Resume 被调几次、是否交错都一样，已确认的行绝不会被重新倒计时。
// 只有读库失败才返回错误，返回前推送 alert 提醒人用 SSH 检查；调用方只记日志，不要因此退出。
func (g *Guard) Resume(ctx context.Context) error {
	rows, err := g.listResumable(ctx)
	if err != nil {
		g.logger.Error("启动时没能读出上次未完成的危险改动", "error", redactErr(err))
		g.hub.Alert(AlertResumeMessage)
		return err
	}
	// 解密放在锁外，锁里只做内存登记，不在锁里碰数据库。
	snaps := make([]string, len(rows))
	derrs := make([]error, len(rows))
	for i, r := range rows {
		if r.status == StatusPending {
			snaps[i], derrs[i] = g.db.Decrypt(r.snapshotEnc)
		}
	}
	type clash struct {
		kind         string
		id, activeID int64
	}
	var clashes []clash
	g.mu.Lock()
	touched := map[string]bool{}
	for i, r := range rows {
		if g.seen[r.id] {
			continue
		}
		g.seen[r.id] = true
		touched[r.kind] = true
		if r.status != StatusPending {
			g.unsaved[r.kind] = append(g.unsaved[r.kind], r.id)
			continue
		}
		// 在锁里读出正在进行的那条的编号（A1）：放锁以后它随时可能被换掉。
		if cur, ok := g.active[r.kind]; ok {
			clashes = append(clashes, clash{kind: r.kind, id: r.id, activeID: cur.id})
			continue
		}
		g.active[r.kind] = &entry{
			id:        r.id,
			kind:      r.kind,
			tokenHash: r.tokenHash,
			snapshot:  snaps[i],
			decErr:    derrs[i],
			timeout:   resumedTimeout(r),
			deadline:  r.deadline,
			state:     stateHeld,
		}
	}
	now := g.now()
	var todo []work
	for name := range touched {
		if k, ok := g.kinds[name]; ok {
			todo = append(todo, g.takeLocked(k, now))
		} else if g.sealed {
			todo = append(todo, g.sealLocked(name))
		}
	}
	g.mu.Unlock()

	for _, c := range clashes {
		// 001 的部分唯一索引保证同类型只有一条 pending，走到这里说明数据不一致，只记日志，交给正在进行的那条自己的流程。
		g.logger.Error("重启恢复时发现同类型已有别的改动在进行", "kind", c.kind, "id", c.id, "active_id", c.activeID)
	}
	for _, w := range todo {
		g.runWork(ctx, w)
	}
	return nil
}

// resumedTimeout 由存档时间和截止时间推算原来的等待时间，只用来写“N 秒内没有确认”的原因；推算不出时按 30～60 秒取最近值。
func resumedTimeout(r row) time.Duration {
	d := r.deadline.Sub(r.created).Round(time.Second)
	if d < MinTimeout {
		return MinTimeout
	}
	if d > MaxTimeout {
		return MaxTimeout
	}
	return d
}
