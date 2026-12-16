package jobs

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// insertRow 直接往 core_tasks 写一行，用来准备“上次运行留下的”记录。
func insertRow(t *testing.T, e *env, id, status string, finished time.Time) {
	t.Helper()
	fin := ""
	if !finished.IsZero() {
		fin = clock.FormatUTC(finished)
	}
	_, err := e.db.Exec(context.Background(),
		"INSERT INTO core_tasks (task_id, kind, module, status, created_at, finished_at) VALUES (?, 'test.row', 'test', ?, ?, ?)",
		id, status, clock.FormatUTC(startTime), fin)
	if err != nil {
		t.Fatal(err)
	}
}

func TestMarkInterrupted(t *testing.T) {
	e := newEnv(t)
	insertRow(t, e, "p1", StatusPending, time.Time{})
	insertRow(t, e, "r1", StatusRunning, time.Time{})
	insertRow(t, e, "s1", StatusSucceeded, startTime)
	n, err := e.m.MarkInterrupted(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("应改 2 条：%d %v", n, err)
	}
	for _, id := range []string{"p1", "r1"} {
		tk, err := e.m.Get(context.Background(), id)
		if err != nil || tk.Status != StatusInterrupted || tk.FinishedAt == "" || tk.Error == nil || tk.Error.Code != errs.JobsInterrupted {
			t.Fatalf("%s 应标成 interrupted：%+v %v", id, tk, err)
		}
	}
	if tk, _ := e.m.Get(context.Background(), "s1"); tk.Status != StatusSucceeded {
		t.Fatalf("已结束的任务不应改：%s", tk.Status)
	}
	if n, err := e.m.MarkInterrupted(context.Background()); err != nil || n != 0 {
		t.Fatalf("第二次应改 0 条：%d %v", n, err)
	}
}

func TestMarkInterruptedAndGetDatabaseErrors(t *testing.T) {
	e := newEnv(t)
	if err := e.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.MarkInterrupted(context.Background()); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("应返回 store.query_failed：%v", err)
	}
	if _, err := e.m.Get(context.Background(), "x"); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("应返回 store.query_failed：%v", err)
	}
}

func TestGetNotFound(t *testing.T) {
	e := newEnv(t)
	if _, err := e.m.Get(context.Background(), "0123456789abcdef0123456789abcdef"); !errs.Is(err, errs.CoreNotFound) {
		t.Fatalf("查不到应返回 core.not_found：%v", err)
	}
}

func TestCleanup(t *testing.T) {
	e := newEnv(t)
	old := startTime.Add(-31 * 24 * time.Hour)
	insertRow(t, e, "old_ok", StatusSucceeded, old)
	insertRow(t, e, "old_fail", StatusFailed, old)
	insertRow(t, e, "old_running", StatusRunning, time.Time{})
	for i := 0; i < 4; i++ {
		insertRow(t, e, "new"+strconv.Itoa(i), StatusInterrupted, startTime.Add(-time.Hour))
	}
	e.m.keepFinished = 2
	r, err := e.m.cleanup(context.Background())
	if err != nil || r.DeletedOld != 2 || r.DeletedExtra != 2 {
		t.Fatalf("清理结果不对：%+v %v", r, err)
	}
	for id, want := range map[string]bool{"old_ok": false, "old_running": true, "new0": false, "new1": false, "new2": true, "new3": true} {
		_, err := e.m.Get(context.Background(), id)
		if (err == nil) != want {
			t.Fatalf("%s 保留应为 %v：%v", id, want, err)
		}
	}
	if err := e.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.cleanup(context.Background()); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库坏了应返回 store.query_failed：%v", err)
	}
}

func TestCleanupJobRunsDaily(t *testing.T) {
	e := newEnv(t)
	insertRow(t, e, "old_ok", StatusSucceeded, startTime.Add(-40*24*time.Hour))
	e.m.Start(context.Background())
	// 现在是北京时间 04:00，清理任务 04:30 执行，也就是 30 分钟后。
	e.now.set(startTime.Add(30 * time.Minute))
	e.timers.fire(t, 30*time.Minute)
	tk := waitStatus(t, e, taskIDOf(t, e, CleanupJobName), StatusSucceeded)
	if string(tk.Result) != `{"deleted_old":1,"deleted_extra":0}` || tk.Module != "core" {
		t.Fatalf("清理任务结果不对：%+v %s", tk, tk.Result)
	}
	if e.timers.active(24*time.Hour) != 1 {
		t.Fatal("清理任务应排到第二天 04:30")
	}
}
