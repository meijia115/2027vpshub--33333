package jobs

import (
	"context"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// 内部清理任务的固定设置：每天 04:30（面板时区）删除 30 天前已结束的任务，且只保留最新 5000 条已结束任务。
// 1GB 小机器上任务表不清理会越来越大，拖慢查询和备份。
const (
	CleanupJobName = "core.tasks_cleanup"
	CleanupHour    = 4
	CleanupMinute  = 30
	CleanupMaxAge  = 30 * 24 * time.Hour
)

// CleanupResult 是清理任务存进 result 的内容。
type CleanupResult struct {
	DeletedOld   int64 `json:"deleted_old"`   // 因为超过 30 天删掉的条数
	DeletedExtra int64 `json:"deleted_extra"` // 因为超过保留条数删掉的条数
}

// cleanupJob 返回内部清理任务。只删已结束（succeeded、failed、interrupted）的任务，正在进行的绝不碰。
func (m *Manager) cleanupJob() Job {
	return Job{Name: CleanupJobName, Module: "core", Run: func(ctx context.Context, _ Progress) (any, error) {
		return m.cleanup(ctx)
	}}
}

// cleanup 分两条语句删除；两条都用 db.Exec，不放进 db.Tx，免得占住唯一的写连接时再去写。
func (m *Manager) cleanup(ctx context.Context) (CleanupResult, error) {
	var r CleanupResult
	cutoff := clock.FormatUTC(m.now().Add(-CleanupMaxAge))
	// finished_at 存的是固定宽度的 RFC 3339 UTC 文字，按文字比较就是按时间比较。
	res, err := m.db.Exec(ctx,
		"DELETE FROM core_tasks WHERE status IN (?, ?, ?) AND finished_at <> '' AND finished_at < ?",
		StatusSucceeded, StatusFailed, StatusInterrupted, cutoff)
	if err != nil {
		return r, err
	}
	if r.DeletedOld, err = res.RowsAffected(); err != nil {
		return r, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	res, err = m.db.Exec(ctx,
		"DELETE FROM core_tasks WHERE status IN (?, ?, ?) AND id NOT IN (SELECT id FROM core_tasks WHERE status IN (?, ?, ?) ORDER BY id DESC LIMIT ?)",
		StatusSucceeded, StatusFailed, StatusInterrupted, StatusSucceeded, StatusFailed, StatusInterrupted, m.keepFinished)
	if err != nil {
		return r, err
	}
	if r.DeletedExtra, err = res.RowsAffected(); err != nil {
		return r, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return r, nil
}
