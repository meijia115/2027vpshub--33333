package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// 任务状态，只能是 001 建表脚本 CHECK 允许的五种。
const (
	StatusPending     = "pending"
	StatusRunning     = "running"
	StatusSucceeded   = "succeeded"
	StatusFailed      = "failed"
	StatusInterrupted = "interrupted"
)

// writeTimeout 是任务收尾写库的上限。收尾不用任务自己的上下文：Stop 超时取消任务后，结果仍要能写进去。
const writeTimeout = 10 * time.Second

// Task 是 core_tasks 里的一行，给 GET /api/tasks/<id> 用。时间都是 UTC 的 RFC 3339 文字，还没发生时为空。
type Task struct {
	ID         string          `json:"task_id"`
	Kind       string          `json:"kind"`
	Module     string          `json:"module"`
	Status     string          `json:"status"`
	CreatedAt  string          `json:"created_at"`
	StartedAt  string          `json:"started_at"`
	FinishedAt string          `json:"finished_at"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      *errs.Public    `json:"error,omitempty"`
}

// insertTask 新建一行 pending 任务。
func (m *Manager) insertTask(ctx context.Context, id string, job Job) error {
	_, err := m.db.Exec(ctx,
		"INSERT INTO core_tasks (task_id, kind, module, status, created_at) VALUES (?, ?, ?, ?, ?)",
		id, job.Name, job.Module, StatusPending, clock.FormatUTC(m.now()))
	return err
}

// markRunning 把任务改成 running 并记下开始时间。
func (m *Manager) markRunning(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	_, err := m.db.Exec(ctx,
		"UPDATE core_tasks SET status = ?, started_at = ? WHERE task_id = ?",
		StatusRunning, clock.FormatUTC(m.now()), id)
	return err
}

// finishTask 写下任务的结束状态。失败时只存 errs.ToPublic 的三项，绝不存 Detail（02 号第三节）。
func (m *Manager) finishTask(id, status, result string, cause error) error {
	var p errs.Public
	if cause != nil {
		p = errs.ToPublic(cause)
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	_, err := m.db.Exec(ctx,
		"UPDATE core_tasks SET status = ?, finished_at = ?, result = ?, error_code = ?, error_what = ?, error_fix = ? WHERE task_id = ?",
		status, clock.FormatUTC(m.now()), result, p.Code, p.What, p.Fix, id)
	return err
}

// MarkInterrupted 在面板启动时、Start 之前调用：上次没结束的 pending、running 任务一律标成 interrupted，返回改了几条。
// 进程已经重启，这些任务不可能再继续，留着 running 会让网页一直转圈。
func (m *Manager) MarkInterrupted(ctx context.Context) (int, error) {
	p := errs.ToPublic(errs.New(errs.JobsInterrupted, "", ""))
	res, err := m.db.Exec(ctx,
		"UPDATE core_tasks SET status = ?, finished_at = ?, error_code = ?, error_what = ?, error_fix = ? WHERE status IN (?, ?)",
		StatusInterrupted, clock.FormatUTC(m.now()), p.Code, p.What, p.Fix, StatusPending, StatusRunning)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	return int(n), nil
}

// Get 按任务编号读一行任务；查不到返回 core.not_found。
func (m *Manager) Get(ctx context.Context, taskID string) (Task, error) {
	var t Task
	var result, code, what, fix string
	err := m.db.QueryRow(ctx,
		"SELECT task_id, kind, module, status, created_at, started_at, finished_at, result, error_code, error_what, error_fix FROM core_tasks WHERE task_id = ?",
		taskID).Scan(&t.ID, &t.Kind, &t.Module, &t.Status, &t.CreatedAt, &t.StartedAt, &t.FinishedAt, &result, &code, &what, &fix)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errs.New(errs.CoreNotFound, "没有找到这个任务", "任务记录可能已被清理，需要的话请重新操作")
	}
	if err != nil {
		return Task{}, errs.Wrap(err, errs.StoreQueryFailed, "", "")
	}
	if result != "" {
		t.Result = json.RawMessage(result)
	}
	if code != "" {
		t.Error = &errs.Public{Code: code, What: what, Fix: fix}
	}
	return t, nil
}
