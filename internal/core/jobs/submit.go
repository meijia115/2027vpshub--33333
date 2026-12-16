package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// Submit 提交一个手动任务：建好 pending 任务行后立刻返回编号，任务在后台执行。
// 同名任务正在进行时返回 core.conflict，不建任务行；面板正在停止时也返回 core.conflict。
func (m *Manager) Submit(ctx context.Context, job Job) (string, error) {
	if err := validate(job); err != nil {
		return "", err
	}
	if err := m.reserve(job.Name); err != nil {
		return "", err
	}
	id, err := m.create(ctx, job)
	if err != nil {
		m.release(job.Name)
		return "", err
	}
	go m.execute(id, job, true)
	return id, nil
}

// create 生成任务编号并写入 pending 任务行。
func (m *Manager) create(ctx context.Context, job Job) (string, error) {
	id, err := m.newID()
	if err != nil {
		return "", errs.Wrap(err, errs.CoreInternal, "", "")
	}
	if err := m.insertTask(ctx, id, job); err != nil {
		return "", err
	}
	return id, nil
}

// execute 等内存、执行、收尾。调用前任务名已由 reserve 占住，这里结束时负责放开。
func (m *Manager) execute(id string, job Job, manual bool) {
	defer m.release(job.Name)
	if err := m.waitMemory(id, job, manual); err != nil {
		status := StatusFailed
		if errs.Is(err, errs.JobsInterrupted) {
			status = StatusInterrupted
		}
		m.finish(id, job, status, "", err)
		return
	}
	if err := m.markRunning(id); err != nil {
		m.logger.Error("任务状态改成执行中失败", "task_id", id, "err", secret.Redact(err.Error()))
	}
	res, err := m.safeRun(id, job)
	if err != nil {
		m.finish(id, job, StatusFailed, "", err)
		return
	}
	m.finish(id, job, StatusSucceeded, m.encodeResult(id, res), nil)
}

// finish 写结束状态并推送 task.done。写库失败只记日志：任务本身已经结束，推送仍要发出去。
func (m *Manager) finish(id string, job Job, status, result string, cause error) {
	if err := m.finishTask(id, status, result, cause); err != nil {
		m.logger.Error("写任务结束状态失败", "task_id", id, "err", secret.Redact(err.Error()))
	}
	if cause != nil {
		m.logger.Warn("任务失败", "job", secret.Redact(job.Name), "task_id", id, "err", secret.Redact(cause.Error()))
	}
	if m.hub != nil {
		m.hub.Done(id, job.Module, cause)
	}
}

// safeRun 执行任务，并把 panic 当作 core.internal 失败，面板不崩溃（03 号第三节第 6 条）。
func (m *Manager) safeRun(id string, job Job) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			res = nil
			err = errs.New(errs.CoreInternal, "", "").WithDetail("任务 " + job.Name + " 崩溃：" + fmt.Sprint(r))
			m.logger.Error("任务崩溃，已拦下", "job", secret.Redact(job.Name), "task_id", id, "panic", secret.Redact(fmt.Sprint(r)))
		}
	}()
	return job.Run(m.base, func(msg string) { m.progress(id, job.Module, msg) })
}

// encodeResult 把返回值转成 JSON 文字。nil 不存；转不了或超过 64KB 时不存原文，改存一句说明，免得撑大数据库。
func (m *Manager) encodeResult(id string, res any) string {
	if res == nil {
		return ""
	}
	b, err := json.Marshal(res)
	if err != nil {
		m.logger.Warn("任务结果无法转成 JSON，没有保存", "task_id", id, "err", secret.Redact(err.Error()))
		return note("结果无法转成 JSON，没有保存")
	}
	if len(b) > MaxResultBytes {
		m.logger.Warn("任务结果超过 64KB，没有保存", "task_id", id, "bytes", len(b))
		return note("结果太长（" + strconv.Itoa(len(b)) + " 字节），没有保存")
	}
	return string(b)
}

// note 把一句说明写成 JSON 字符串，保证 result 列永远是合法 JSON。
func note(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b)
}
