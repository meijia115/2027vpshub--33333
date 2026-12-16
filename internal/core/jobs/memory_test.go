package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/host"
)

// countingJob 返回一个需要 200MB 空闲内存、会记下执行次数的任务。
func countingJob(name string, runs *atomic.Int32) Job {
	return Job{Name: name, Module: "test", MinFreeMB: 200, Run: func(context.Context, Progress) (any, error) {
		runs.Add(1)
		return nil, nil
	}}
}

func TestManualLowMemoryFailsAfterThreeDeferrals(t *testing.T) {
	e := newEnv(t)
	e.memory.set(100 * bytesPerMB)
	var runs atomic.Int32
	id, err := e.m.Submit(context.Background(), countingJob("test.mem", &runs))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < ManualMaxDeferrals; i++ {
		waitUntil(t, "等推迟计时器", func() bool { return e.timers.active(LowMemoryDelay) == 1 })
		if tk, _ := e.m.Get(context.Background(), id); tk.Status != StatusPending {
			t.Fatalf("推迟期间应保持 pending：%s", tk.Status)
		}
		e.timers.fire(t, LowMemoryDelay)
	}
	tk := waitStatus(t, e, id, StatusFailed)
	if tk.Error.Code != errs.JobsLowMemory || runs.Load() != 0 {
		t.Fatalf("推迟 3 次后应失败且不执行：%+v %d", tk.Error, runs.Load())
	}
}

func TestManualLowMemoryRecovers(t *testing.T) {
	e := newEnv(t)
	e.memory.set(100 * bytesPerMB)
	var runs atomic.Int32
	id, err := e.m.Submit(context.Background(), countingJob("test.mem", &runs))
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "等推迟计时器", func() bool { return e.timers.active(LowMemoryDelay) == 1 })
	e.memory.set(200 * bytesPerMB)
	e.timers.fire(t, LowMemoryDelay)
	waitStatus(t, e, id, StatusSucceeded)
	if runs.Load() != 1 {
		t.Fatalf("内存够了应执行一次，实际 %d", runs.Load())
	}
}

func TestMemoryReadErrorDoesNotDefer(t *testing.T) {
	e := newEnv(t)
	e.memory.set(0)
	e.memErr.set(errors.New("FAKE_SECRET_meminfo"))
	var runs atomic.Int32
	id, err := e.m.Submit(context.Background(), countingJob("test.mem", &runs))
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, id, StatusSucceeded)
	if runs.Load() != 1 || e.timers.active(LowMemoryDelay) != 0 {
		t.Fatal("取内存失败时应照常执行、不推迟")
	}
	if !strings.Contains(e.log.String(), "读取可用内存失败") {
		t.Fatalf("应写日志：%s", e.log.String())
	}
}

func TestStopWhileDeferredMarksInterrupted(t *testing.T) {
	e := newEnv(t)
	e.memory.set(0)
	var runs atomic.Int32
	id, err := e.m.Submit(context.Background(), countingJob("test.mem", &runs))
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "等推迟计时器", func() bool { return e.timers.active(LowMemoryDelay) == 1 })
	if err := e.m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tk := waitStatus(t, e, id, StatusInterrupted); tk.Error.Code != errs.JobsInterrupted {
		t.Fatalf("Stop 时推迟中的任务应标成 interrupted：%+v", tk.Error)
	}
}

func TestDatabaseFailsDuringDeferral(t *testing.T) {
	e := newEnv(t)
	e.memory.set(0)
	var runs atomic.Int32
	if _, err := e.m.Submit(context.Background(), countingJob("test.mem", &runs)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "等推迟计时器", func() bool { return e.timers.active(LowMemoryDelay) == 1 })
	// 推迟期间数据库坏了：改状态失败只记日志，任务照常执行，面板不崩溃。
	if err := e.db.Close(); err != nil {
		t.Fatal(err)
	}
	e.memory.set(4096 * bytesPerMB)
	e.timers.fire(t, LowMemoryDelay)
	waitUntil(t, "等任务执行", func() bool { return runs.Load() == 1 })
	waitUntil(t, "等收尾日志", func() bool { return strings.Contains(e.log.String(), "写任务结束状态失败") })
	if !strings.Contains(e.log.String(), "任务状态改成执行中失败") {
		t.Fatalf("应写日志：%s", e.log.String())
	}
}

func TestHugeMinFreeMB(t *testing.T) {
	e := newEnv(t)
	e.memory.set(^uint64(0) - 1)
	job := Job{Name: "test.huge", MinFreeMB: ^uint64(0)}
	if e.m.memoryEnough(context.Background(), job) {
		t.Fatal("换算溢出时应当作需要最大值")
	}
	e.m.mem = nil
	if !e.m.memoryEnough(context.Background(), job) {
		t.Fatal("没有取内存函数时不检查")
	}
}

func TestProbeMemory(t *testing.T) {
	p := config.ForRoot(t.TempDir())
	probe := host.New(p, nil)
	f := ProbeMemory(probe)
	if _, err := f(context.Background()); !errs.Is(err, errs.HostReadFailed) {
		t.Fatalf("文件不存在应出错：%v", err)
	}
	if err := os.MkdirAll(filepath.Dir(p.MemInfo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.MemInfo, []byte("MemTotal: 2000 kB\nMemAvailable: 1000 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := f(context.Background())
	if err != nil || got != 1000*1024 {
		t.Fatalf("应返回 MemAvailable 的字节数：%d %v", got, err)
	}
}
