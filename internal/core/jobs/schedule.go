package jobs

import (
	"context"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// schedule 是一个登记好的定时任务。next、timer 只在持有 Manager.mu 时读写。
type schedule struct {
	job      Job
	daily    bool
	hour     int
	minute   int
	interval time.Duration
	next     time.Time
	timer    stopper
}

// Daily 登记一个每天 hour:minute（面板时区）执行的任务。时间超出范围返回 clock.invalid_schedule，同名重复登记返回 core.conflict。
func (m *Manager) Daily(job Job, hour, minute int) error {
	if err := validate(job); err != nil {
		return err
	}
	if _, err := m.clk.NextDaily(m.now(), hour, minute); err != nil {
		return err
	}
	return m.add(&schedule{job: job, daily: true, hour: hour, minute: minute})
}

// Every 登记一个固定间隔执行的任务；间隔短于 1 分钟返回 core.invalid_argument，免得把小机器拖垮。
func (m *Manager) Every(job Job, interval time.Duration) error {
	if err := validate(job); err != nil {
		return err
	}
	if interval < MinInterval {
		return errs.New(errs.CoreInvalidArgument, "定时任务的间隔不能短于 1 分钟", "请把日志发给我").WithDetail("任务：" + job.Name)
	}
	return m.add(&schedule{job: job, interval: interval})
}

// add 记下定时任务；已经 Start 的话立刻排上，保证 Start 之后登记的也会执行。
func (m *Manager) add(s *schedule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return errStopped()
	}
	if _, ok := m.scheds[s.job.Name]; ok {
		return errs.New(errs.CoreConflict, "这个定时任务已经登记过了", "请把日志发给我").WithDetail("任务：" + s.job.Name)
	}
	m.scheds[s.job.Name] = s
	if m.started {
		m.armLocked(s)
	}
	return nil
}

// armLocked 算出下一次执行时间并设好计时器，调用方必须持有 mu。
// 每次都重新按面板时区计算，所以时区改了以后，下一次排期就按新时区。
// 每天的任务从“上一次排期”和“现在”中较晚的那个往后算：计时器偶尔提前一点点醒来，也不会同一天跑两次。
func (m *Manager) armLocked(s *schedule) {
	now := m.now()
	next := now.Add(s.interval)
	if s.daily {
		from := now
		if s.next.After(from) {
			from = s.next
		}
		n, err := m.clk.NextDaily(from, s.hour, s.minute)
		if err != nil {
			// 登记时已经检查过时间范围，按理不会走到这里；万一走到，只记日志，不让面板崩溃。
			m.logger.Error("计算定时任务下一次时间失败", "job", secret.Redact(s.job.Name), "err", secret.Redact(err.Error()))
			return
		}
		next = n
	}
	s.next = next
	s.timer = m.after(next.Sub(now), func() { m.fire(s) })
}

// fire 是计时器到点后的回调：先排好下一次，再执行这一次。
// 同名任务还在进行（包括因内存不够推迟中）时跳过这一次，只写一行日志。
func (m *Manager) fire(s *schedule) {
	name := s.job.Name
	m.mu.Lock()
	if m.stopped || m.scheds[name] != s {
		m.mu.Unlock()
		return
	}
	m.armLocked(s)
	if m.busy[name] {
		m.mu.Unlock()
		m.logger.Info("同名任务还在进行，跳过这一次定时执行", "job", secret.Redact(name))
		return
	}
	m.busy[name] = true
	m.wg.Add(1)
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	id, err := m.create(ctx, s.job)
	cancel()
	if err != nil {
		m.logger.Error("定时任务建任务行失败，跳过这一次", "job", secret.Redact(name), "err", secret.Redact(err.Error()))
		m.release(name)
		return
	}
	m.execute(id, s.job, false)
}

// Start 开始跑定时任务，并自动登记内部清理任务 core.tasks_cleanup。重复调用或 Stop 之后调用不起作用。
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started || m.stopped {
		return
	}
	m.started = true
	if _, ok := m.scheds[CleanupJobName]; !ok {
		m.scheds[CleanupJobName] = &schedule{job: m.cleanupJob(), daily: true, hour: CleanupHour, minute: CleanupMinute}
	}
	for _, s := range m.scheds {
		m.armLocked(s)
	}
	m.logger.InfoContext(ctx, "后台定时任务已开始", "count", len(m.scheds))
}

// Stop 停止接新任务、取消全部计时器，再等正在跑的任务结束，最多等到 ctx 结束。
// 等不及时通知任务停止并返回 core.canceled；推迟中的任务会被标成 interrupted。
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	if !m.stopped {
		m.stopped = true
		close(m.quit)
		for _, s := range m.scheds {
			if s.timer != nil {
				s.timer.Stop()
			}
		}
	}
	m.mu.Unlock()

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		m.cancel()
		return nil
	case <-ctx.Done():
		m.cancel()
		return errs.Wrap(ctx.Err(), errs.CoreCanceled, "等待后台任务结束超时，已通知它们停止", "")
	}
}
