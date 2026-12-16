package jobs

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// taskIDOf 返回某个任务名最新一行的任务编号。
func taskIDOf(t *testing.T, e *env, kind string) string {
	t.Helper()
	var id string
	waitUntil(t, "等任务行 "+kind, func() bool {
		err := e.db.QueryRow(context.Background(), "SELECT task_id FROM core_tasks WHERE kind = ? ORDER BY id DESC LIMIT 1", kind).Scan(&id)
		return err == nil
	})
	return id
}

func TestDailyFollowsPanelTimezone(t *testing.T) {
	e := newEnv(t)
	// 现在是北京时间 04:00，每天 05:00 的任务 1 小时后执行；清理任务 04:30，也就是 30 分钟后。
	if err := e.m.Daily(okJob("test.daily", 1), 5, 0); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	if e.timers.active(time.Hour) != 1 || e.timers.active(30*time.Minute) != 1 {
		t.Fatal("Start 应排上登记的任务和清理任务")
	}
	// 面板时区改成纽约以后，下一次按新时区排：纽约 12-15 16:00，下一个 05:00 在第二天，13 小时后。
	e.zone.set("America/New_York")
	e.now.set(startTime.Add(time.Hour))
	e.timers.fire(t, time.Hour)
	waitStatus(t, e, taskIDOf(t, e, "test.daily"), StatusSucceeded)
	if e.timers.active(13*time.Hour) != 1 {
		t.Fatal("时区改了以后下一次应按新时区排期")
	}
}

func TestDailyAfterStartCrossesDay(t *testing.T) {
	e := newEnv(t)
	e.m.Start(context.Background())
	e.now.set(startTime.Add(90 * time.Minute)) // 北京时间 05:30，今天的 05:00 已过
	if err := e.m.Daily(okJob("test.daily", nil), 5, 0); err != nil {
		t.Fatal(err)
	}
	if e.timers.active(23*time.Hour+30*time.Minute) != 1 {
		t.Fatal("Start 之后登记的任务应排到第二天 05:00")
	}
}

func TestDailyEarlyWakeDoesNotRunTwice(t *testing.T) {
	e := newEnv(t)
	if err := e.m.Daily(okJob("test.daily", nil), 5, 0); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	// 计时器提前醒来（“现在”还没到 05:00），下一次也必须排到明天，不能同一天再跑一次。
	e.timers.fire(t, time.Hour)
	waitUntil(t, "等下一次排期", func() bool { return e.timers.active(25*time.Hour) == 1 })
}

func TestRegisterErrors(t *testing.T) {
	e := newEnv(t)
	if err := e.m.Daily(okJob("test.bad", nil), 24, 0); !errs.Is(err, errs.ClockInvalidSchedule) {
		t.Fatalf("时间超范围应返回 clock.invalid_schedule：%v", err)
	}
	if err := e.m.Daily(Job{Name: "test.norun"}, 1, 0); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("没有执行内容应返回 core.invalid_argument：%v", err)
	}
	if err := e.m.Every(okJob("test.fast", nil), 30*time.Second); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("间隔短于 1 分钟应返回 core.invalid_argument：%v", err)
	}
	if err := e.m.Every(Job{Run: okJob("x", nil).Run}, time.Hour); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("没有名字应返回 core.invalid_argument：%v", err)
	}
	if err := e.m.Every(okJob("test.dup", nil), MinInterval); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Daily(okJob("test.dup", nil), 1, 0); !errs.Is(err, errs.CoreConflict) {
		t.Fatalf("同名重复登记应返回 core.conflict：%v", err)
	}
}

func TestScheduledSkipsWhenBusy(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	job := Job{Name: "test.busy", Run: func(context.Context, Progress) (any, error) {
		<-release
		return nil, nil
	}}
	if err := e.m.Every(job, 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	e.m.Start(context.Background()) // 重复 Start 不重复排期
	if e.timers.active(2*time.Hour) != 1 {
		t.Fatal("重复 Start 不应重复排期")
	}
	e.timers.fire(t, 2*time.Hour)
	id := taskIDOf(t, e, "test.busy")
	waitStatus(t, e, id, StatusRunning)
	e.timers.fire(t, 2*time.Hour)
	waitUntil(t, "等跳过日志", func() bool { return strings.Contains(e.log.String(), "跳过这一次定时执行") })
	if n := countRows(t, e, "test.busy"); n != 1 {
		t.Fatalf("同名在跑时定时任务应跳过，实际 %d 行", n)
	}
	close(release)
	waitStatus(t, e, id, StatusSucceeded)
}

func TestScheduledLowMemoryDefers(t *testing.T) {
	e := newEnv(t)
	e.memory.set(0)
	var runs atomic.Int32
	if err := e.m.Every(countingJob("test.mem", &runs), 3*time.Hour); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	e.timers.fire(t, 3*time.Hour)
	waitUntil(t, "等推迟计时器", func() bool { return e.timers.active(LowMemoryDelay) == 1 })
	id := taskIDOf(t, e, "test.mem")
	if tk, _ := e.m.Get(context.Background(), id); tk.Status != StatusPending {
		t.Fatalf("推迟期间应保持 pending：%s", tk.Status)
	}
	// 推迟期间正常排期照样到点，但会按“同名在跑”跳过，不会越积越多。
	e.timers.fire(t, 3*time.Hour)
	waitUntil(t, "等跳过日志", func() bool { return strings.Contains(e.log.String(), "跳过这一次定时执行") })
	// 定时任务不限推迟次数：再推迟一次，然后内存够了就执行。
	e.timers.fire(t, LowMemoryDelay)
	waitUntil(t, "等第二次推迟", func() bool { return e.timers.active(LowMemoryDelay) == 1 })
	e.memory.set(4096 * bytesPerMB)
	e.timers.fire(t, LowMemoryDelay)
	waitStatus(t, e, id, StatusSucceeded)
	if runs.Load() != 1 || countRows(t, e, "test.mem") != 1 {
		t.Fatalf("应只执行一次、只有一行：%d", runs.Load())
	}
}

func TestScheduledCreateFailureReleasesName(t *testing.T) {
	e := newEnv(t)
	e.m.newID = func() (string, error) { return "", errors.New("FAKE_SECRET_rand") }
	if err := e.m.Every(okJob("test.id", nil), 4*time.Hour); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	e.timers.fire(t, 4*time.Hour)
	waitUntil(t, "等失败日志", func() bool { return strings.Contains(e.log.String(), "建任务行失败") })
	waitUntil(t, "等任务名放开", func() bool {
		e.m.mu.Lock()
		defer e.m.mu.Unlock()
		return !e.m.busy["test.id"]
	})
}

func TestFireAfterStopOrStale(t *testing.T) {
	e := newEnv(t)
	if err := e.m.Every(okJob("test.stop", nil), time.Hour); err != nil {
		t.Fatal(err)
	}
	e.m.Start(context.Background())
	e.m.mu.Lock()
	s := e.m.scheds["test.stop"]
	e.m.mu.Unlock()
	e.m.fire(&schedule{job: s.job, interval: time.Hour}) // 不是登记的那一份，不执行
	if err := e.m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.m.fire(s) // 停止以后到点也不执行
	if n := countRows(t, e, "test.stop"); n != 0 {
		t.Fatalf("不应执行，实际 %d 行", n)
	}
}
