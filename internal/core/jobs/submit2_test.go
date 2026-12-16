package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func TestResultTooLongOrNotJSON(t *testing.T) {
	e := newEnv(t)
	id, err := e.m.Submit(context.Background(), okJob("test.long", strings.Repeat("a", MaxResultBytes+1)))
	if err != nil {
		t.Fatal(err)
	}
	tk := waitStatus(t, e, id, StatusSucceeded)
	if !strings.Contains(string(tk.Result), "没有保存") || len(tk.Result) > 200 {
		t.Fatalf("超长结果不应保存原文：%s", tk.Result)
	}
	id, err = e.m.Submit(context.Background(), okJob("test.chan", make(chan int)))
	if err != nil {
		t.Fatal(err)
	}
	tk = waitStatus(t, e, id, StatusSucceeded)
	if !strings.Contains(string(tk.Result), "无法转成 JSON") {
		t.Fatalf("转不了 JSON 时应存说明：%s", tk.Result)
	}
	if !strings.Contains(e.log.String(), "超过 64KB") {
		t.Fatalf("应写日志：%s", e.log.String())
	}
}

func TestSubmitIDAndDatabaseErrors(t *testing.T) {
	e := newEnv(t)
	e.m.newID = func() (string, error) { return "", errors.New("FAKE_SECRET_rand") }
	if _, err := e.m.Submit(context.Background(), okJob("test.id", nil)); !errs.Is(err, errs.CoreInternal) {
		t.Fatalf("取随机编号失败应返回 core.internal：%v", err)
	}
	e.m.newID = func() (string, error) { return "0123456789abcdef0123456789abcdef", nil }
	if err := e.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Submit(context.Background(), okJob("test.id", nil)); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("写库失败应返回 store.query_failed：%v", err)
	}
	// 失败后任务名必须放开，否则这个任务以后永远提交不了。
	e.m.mu.Lock()
	busy := e.m.busy["test.id"]
	e.m.mu.Unlock()
	if busy {
		t.Fatal("建任务行失败后应放开任务名")
	}
}

func TestStopRejectsNewWork(t *testing.T) {
	e := newEnv(t)
	if err := e.m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Submit(context.Background(), okJob("test.after", nil)); !errs.Is(err, errs.CoreConflict) {
		t.Fatalf("Stop 后应拒绝新任务：%v", err)
	}
	if err := e.m.Every(okJob("test.after", nil), time.Hour); !errs.Is(err, errs.CoreConflict) {
		t.Fatalf("Stop 后应拒绝登记定时任务：%v", err)
	}
	// 重复 Stop 不出错；Stop 之后 Start 不起作用。
	if err := e.m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	if e.timers.active(0) != 0 || len(e.timers.timers) != 0 {
		t.Fatal("Stop 之后 Start 不应排任何计时器")
	}
}

func TestStopWaitsForRunningTask(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	id, err := e.m.Submit(context.Background(), Job{Name: "test.wait", Run: func(context.Context, Progress) (any, error) {
		<-release
		return "done", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, id, StatusRunning)
	stopped := make(chan error, 1)
	go func() { stopped <- e.m.Stop(context.Background()) }()
	select {
	case err := <-stopped:
		t.Fatalf("任务还在跑，Stop 不应返回：%v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(waitLimit):
		t.Fatal("任务结束后 Stop 应返回")
	}
	if tk := waitStatus(t, e, id, StatusSucceeded); string(tk.Result) != `"done"` {
		t.Fatalf("结果不对：%s", tk.Result)
	}
}

func TestStopTimeoutCancelsTask(t *testing.T) {
	e := newEnv(t)
	id, err := e.m.Submit(context.Background(), Job{Name: "test.slow", Run: func(ctx context.Context, _ Progress) (any, error) {
		<-ctx.Done()
		return nil, errs.Wrap(ctx.Err(), errs.CoreCanceled, "", "")
	}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, id, StatusRunning)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	t.Cleanup(cancel)
	if err := e.m.Stop(ctx); !errs.Is(err, errs.CoreCanceled) {
		t.Fatalf("等不及时应返回 core.canceled：%v", err)
	}
	if tk := waitStatus(t, e, id, StatusFailed); tk.Error.Code != errs.CoreCanceled {
		t.Fatalf("任务应因取消而失败：%+v", tk.Error)
	}
}
