package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
)

// waitStatus 等任务变成指定状态并返回任务行。
func waitStatus(t *testing.T, e *env, id, status string) Task {
	t.Helper()
	var got Task
	waitUntil(t, "等任务变成 "+status, func() bool {
		tk, err := e.m.Get(context.Background(), id)
		got = tk
		return err == nil && tk.Status == status
	})
	return got
}

// countRows 返回 core_tasks 里某个任务名的行数。
func countRows(t *testing.T, e *env, kind string) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(context.Background(), "SELECT COUNT(*) FROM core_tasks WHERE kind = ?", kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func okJob(name string, res any) Job {
	return Job{Name: name, Module: "test", Run: func(_ context.Context, p Progress) (any, error) {
		p("正在测试")
		return res, nil
	}}
}

func TestSubmitSuccess(t *testing.T) {
	e := newEnv(t)
	ch, cancel, err := e.hub.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	id, err := e.m.Submit(context.Background(), okJob("test.ok", map[string]int{"n": 1}))
	if err != nil || len(id) != 32 {
		t.Fatalf("提交失败：%q %v", id, err)
	}
	tk := waitStatus(t, e, id, StatusSucceeded)
	if string(tk.Result) != `{"n":1}` || tk.Error != nil || tk.StartedAt == "" || tk.FinishedAt == "" || tk.Kind != "test.ok" || tk.Module != "test" {
		t.Fatalf("任务行不对：%+v", tk)
	}
	var types []string
	for len(types) < 2 {
		select {
		case ev := <-ch:
			types = append(types, ev.Type)
		case <-time.After(waitLimit):
			t.Fatalf("没收到推送：%v", types)
		}
	}
	if types[0] != events.TypeTaskProgress || types[1] != events.TypeTaskDone {
		t.Fatalf("推送顺序不对：%v", types)
	}
}

func TestSubmitFailureKeepsNoDetail(t *testing.T) {
	e := newEnv(t)
	job := Job{Name: "test.fail", Run: func(context.Context, Progress) (any, error) {
		return nil, errs.New(errs.CoreInvalidArgument, "", "").WithDetail("FAKE_SECRET_detail")
	}}
	id, err := e.m.Submit(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	tk := waitStatus(t, e, id, StatusFailed)
	if tk.Error == nil || tk.Error.Code != errs.CoreInvalidArgument || tk.Result != nil {
		t.Fatalf("失败信息不对：%+v", tk)
	}
	var all string
	if err := e.db.QueryRow(context.Background(), "SELECT result || error_code || error_what || error_fix FROM core_tasks WHERE task_id = ?", id).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(all, "FAKE_SECRET_") {
		t.Fatalf("任务行里不能有 Detail：%s", all)
	}
	// 不是统一错误的一律存成 core.internal，不把英文原文存进去。
	id, err = e.m.Submit(context.Background(), Job{Name: "test.plain", Run: func(context.Context, Progress) (any, error) {
		return nil, errors.New("FAKE_SECRET_plain")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if tk := waitStatus(t, e, id, StatusFailed); tk.Error.Code != errs.CoreInternal {
		t.Fatalf("应存成 core.internal：%+v", tk.Error)
	}
}

func TestSubmitPanicIsCaught(t *testing.T) {
	e := newEnv(t)
	id, err := e.m.Submit(context.Background(), Job{Name: "test.panic", Run: func(context.Context, Progress) (any, error) {
		panic("FAKE_SECRET_boom")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if tk := waitStatus(t, e, id, StatusFailed); tk.Error.Code != errs.CoreInternal {
		t.Fatalf("panic 应算 core.internal：%+v", tk.Error)
	}
	if !strings.Contains(e.log.String(), "任务崩溃") {
		t.Fatalf("应写日志：%s", e.log.String())
	}
	// 同名任务名已经放开，面板也没崩溃，可以再提交。
	id = submitWhenFree(t, e, okJob("test.panic", nil))
	if tk := waitStatus(t, e, id, StatusSucceeded); tk.Result != nil {
		t.Fatalf("nil 结果不应存：%s", tk.Result)
	}
}

// submitWhenFree 等上一个同名任务放开任务名后再提交（收尾写库和放开任务名之间有一小段时间）。
func submitWhenFree(t *testing.T, e *env, job Job) string {
	t.Helper()
	var id string
	waitUntil(t, "等任务名放开", func() bool {
		var err error
		id, err = e.m.Submit(context.Background(), job)
		return err == nil
	})
	return id
}

func TestSubmitConflict(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	job := Job{Name: "test.block", Run: func(context.Context, Progress) (any, error) {
		<-release
		return nil, nil
	}}
	id, err := e.m.Submit(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, id, StatusRunning)
	if _, err := e.m.Submit(context.Background(), job); !errs.Is(err, errs.CoreConflict) {
		t.Fatalf("同名在跑应返回 core.conflict：%v", err)
	}
	if n := countRows(t, e, "test.block"); n != 1 {
		t.Fatalf("冲突时不应建任务行，实际 %d 行", n)
	}
	close(release)
	waitStatus(t, e, id, StatusSucceeded)
	waitUntil(t, "等任务名放开", func() bool {
		_, err := e.m.Submit(context.Background(), okJob("test.block", nil))
		return err == nil
	})
}

func TestSubmitInvalid(t *testing.T) {
	e := newEnv(t)
	for _, job := range []Job{{Run: okJob("x", nil).Run}, {Name: "test.norun"}} {
		if _, err := e.m.Submit(context.Background(), job); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("应返回 core.invalid_argument：%v", err)
		}
	}
}
