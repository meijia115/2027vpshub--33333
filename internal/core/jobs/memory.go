package jobs

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// bytesPerMB 是 1 MB 的字节数；MinFreeMB 按它换算后和 MemoryFunc 的字节数比较。
const bytesPerMB = 1024 * 1024

// memoryEnough 判断空闲内存够不够执行这个任务。
// 取内存失败时当作够：宁可执行，也不能因为读不到内存让证书续期这类任务永远不跑。
func (m *Manager) memoryEnough(ctx context.Context, job Job) bool {
	if job.MinFreeMB == 0 || m.mem == nil {
		return true
	}
	avail, err := m.mem(ctx)
	if err != nil {
		m.logger.Warn("读取可用内存失败，照常执行任务", "job", secret.Redact(job.Name), "err", secret.Redact(err.Error()))
		return true
	}
	need := uint64(math.MaxUint64)
	if job.MinFreeMB <= math.MaxUint64/bytesPerMB {
		need = job.MinFreeMB * bytesPerMB
	}
	return avail >= need
}

// sleep 等 d 这么久；面板停止时提前返回 false。
// 用可替换的计时器而不是 time.Sleep，测试里才能手动“快进”，不用真的等 10 分钟。
func (m *Manager) sleep(d time.Duration) bool {
	fired := make(chan struct{})
	var once sync.Once
	t := m.after(d, func() { once.Do(func() { close(fired) }) })
	select {
	case <-fired:
		return true
	case <-m.quit:
		t.Stop()
		return false
	}
}

// waitMemory 在执行前检查内存，不够就每 10 分钟再看一次，期间任务行保持 pending。
// 手动任务最多推迟 3 次，仍不够返回 jobs.low_memory；定时任务一直等到够为止，
// 等待期间任务名被占着，到点的下一次排期会按“同名在跑”跳过，所以不会越积越多。
// 返回 nil 表示可以执行；面板停止时返回 jobs.interrupted。
func (m *Manager) waitMemory(id string, job Job, manual bool) error {
	for deferrals := 0; ; deferrals++ {
		if m.memoryEnough(m.base, job) {
			return nil
		}
		if manual && deferrals >= ManualMaxDeferrals {
			return errs.New(errs.JobsLowMemory, "", "")
		}
		m.progress(id, job.Module, "内存不够，10 分钟后再试")
		m.logger.Info("空闲内存不够，任务推迟 10 分钟", "job", secret.Redact(job.Name), "task_id", id)
		if !m.sleep(LowMemoryDelay) {
			return errs.New(errs.JobsInterrupted, "", "")
		}
	}
}
