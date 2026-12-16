package guard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// row 是 core_guard 里一条 Resume 要处理的记录：pending，或“已确认、待落盘”。
type row struct {
	id          int64
	tokenHash   string
	kind        string
	snapshotEnc string
	status      string
	deadline    time.Time
	created     time.Time
}

// tokenHash 返回令牌的 SHA-256 十六进制指纹。core_guard.token 不是加密栏，所以库里只存指纹：
// 数据库文件被人拷走也拿不到能用的确认令牌。
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// insertPending 写入一条 pending 记录，截止时间先写成“现在”：万一应用到一半面板崩了，重启后立刻恢复。
func (g *Guard) insertPending(ctx context.Context, hash, kind, snapshotEnc string, now time.Time) (int64, error) {
	ts := clock.FormatUTC(now)
	res, err := g.db.Exec(ctx, `INSERT INTO core_guard (token, kind, snapshot_enc, deadline_at, status, reason, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, '', ?, ?)`, hash, kind, snapshotEnc, ts, StatusPending, ts, ts)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return id, nil
}

// hasPending 判断数据库里这个类型有没有 pending 记录（插入失败时区分“正忙”和“数据库坏了”）。
func (g *Guard) hasPending(ctx context.Context, kind string) bool {
	var n int
	err := g.db.QueryRow(ctx, `SELECT COUNT(*) FROM core_guard WHERE kind = ? AND status = ?`, kind, StatusPending).Scan(&n)
	return err == nil && n > 0
}

// affected 执行一条条件更新，返回是否恰好改到 1 行。“谁先到”就靠它判定。
func (g *Guard) affected(ctx context.Context, query string, args ...any) (bool, error) {
	res, err := g.db.Exec(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return n == 1, nil
}

// setDeadline 自检通过后把截止时间改成“现在 + 超时”。
func (g *Guard) setDeadline(ctx context.Context, id int64, deadline, now time.Time) (bool, error) {
	return g.affected(ctx, `UPDATE core_guard SET deadline_at = ?, updated_at = ? WHERE id = ? AND status = ?`,
		clock.FormatUTC(deadline), clock.FormatUTC(now), id, StatusPending)
}

// markConfirmed 把 pending 且没过截止时间的记录改成 confirmed，同一条 UPDATE 里写 reason（“待落盘”或空）：
// 分成两条的话，两条之间面板崩了就会留下一条“已确认却不知道要不要补存”的记录。
// 时间是固定宽度的 RFC 3339 UTC 文字，可以直接按字符串比大小。
func (g *Guard) markConfirmed(ctx context.Context, id int64, hash, reason string, now time.Time) (bool, error) {
	ts := clock.FormatUTC(now)
	return g.affected(ctx, `UPDATE core_guard SET status = ?, reason = ?, updated_at = ? WHERE id = ? AND token = ? AND status = ? AND deadline_at > ?`,
		StatusConfirmed, reason, ts, id, hash, StatusPending, ts)
}

// markFinal 把 pending 记录改成 reverted 或 failed，并写原因。
func (g *Guard) markFinal(ctx context.Context, id int64, status, reason string, now time.Time) (bool, error) {
	return g.affected(ctx, `UPDATE core_guard SET status = ?, reason = ?, updated_at = ? WHERE id = ? AND status = ?`,
		status, reason, clock.FormatUTC(now), id, StatusPending)
}

// setReason 只改原因（保存到硬盘成功时清空“待落盘”、失败时写原因，状态保持 confirmed）。
func (g *Guard) setReason(ctx context.Context, id int64, reason string, now time.Time) error {
	_, err := g.db.Exec(ctx, `UPDATE core_guard SET reason = ?, updated_at = ? WHERE id = ?`, reason, clock.FormatUTC(now), id)
	return err
}

// listResumable 读出 Resume 要处理的记录：全部 pending，加上“已确认、待落盘”的。
// 时间解析失败的按“已过期”处理：宁可立刻恢复，也不能一直不恢复。
func (g *Guard) listResumable(ctx context.Context) ([]row, error) {
	rows, err := g.db.Query(ctx, `SELECT id, token, kind, snapshot_enc, status, deadline_at, created_at FROM core_guard
WHERE status = ? OR (status = ? AND reason = ?) ORDER BY id`, StatusPending, StatusConfirmed, reasonUnsaved)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []row
	for rows.Next() {
		var r row
		var deadline, created string
		if err := rows.Scan(&r.id, &r.tokenHash, &r.kind, &r.snapshotEnc, &r.status, &deadline, &created); err != nil {
			return nil, errs.Wrap(err, errs.StoreQueryFailed, "", "")
		}
		r.deadline, _ = clock.ParseUTC(deadline)
		r.created, _ = clock.ParseUTC(created)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return out, nil
}
