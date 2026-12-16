package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
	"github.com/meijia115/2027vpshub/internal/core/host"
	"github.com/meijia115/2027vpshub/internal/core/secret"
	"github.com/meijia115/2027vpshub/internal/core/store"
)

// 固定的时间和数量。写成常量是为了让 README、测试和代码说的是同一个数。
const (
	LowMemoryDelay     = 10 * time.Minute // 内存不够时推迟多久再看
	ManualMaxDeferrals = 3                // 手动任务最多推迟几次（共 30 分钟）
	MinInterval        = time.Minute      // Every 允许的最短间隔
	MaxResultBytes     = 64 * 1024        // result 超过这个长度就不存
)

// Job 是一个后台任务的说明。
type Job struct {
	Name      string                                             // 任务名，格式 模块名.动作，例如 sites.cert_renew；同名不并发
	Module    string                                             // 发起模块
	MinFreeMB uint64                                             // 需要的空闲内存（MB），0 表示不检查
	Run       func(ctx context.Context, p Progress) (any, error) // 返回值会转成 JSON 存进 core_tasks.result
}

// Progress 推送一条中文进度（经 events.Hub.Progress）。
type Progress func(message string)

// Registry 给各模块登记定时任务用（02 号第五节 Module.Jobs(j jobs.Registry)）。
type Registry interface {
	Daily(job Job, hour, minute int) error       // 每天 时:分（面板时区）
	Every(job Job, interval time.Duration) error // 固定间隔（最短 1 分钟）
}

// 编译时确认 Manager 满足 Registry，免得签名改了以后各模块登记时才发现。
var _ Registry = (*Manager)(nil)

// MemoryFunc 取服务器当前可用内存，单位字节（和 host.MemInfo.Available 一致）。
type MemoryFunc func(ctx context.Context) (uint64, error)

// ProbeMemory 把 host.Probe 包成 MemoryFunc，真实环境用它；取的是 MemAvailable，不是 MemFree。
func ProbeMemory(p *host.Probe) MemoryFunc {
	return func(ctx context.Context) (uint64, error) {
		mi, err := p.Memory(ctx)
		if err != nil {
			return 0, err
		}
		return mi.Available, nil
	}
}

// stopper 是计时器能被取消的那一部分；*time.Timer 满足它，测试里换成假的。
type stopper interface {
	Stop() bool
}

// afterFunc 和 time.AfterFunc 一样：过 d 之后在别的协程里调用 f。
type afterFunc func(d time.Duration, f func()) stopper

func realAfterFunc(d time.Duration, f func()) stopper {
	return time.AfterFunc(d, f)
}

// Manager 管理手动任务和定时任务。全部共享状态都由 mu 保护，计时器回调和主流程之间没有数据竞争。
type Manager struct {
	db     *store.DB
	clk    *clock.Clock
	hub    *events.Hub
	mem    MemoryFunc
	logger *slog.Logger

	// 下面四项在测试里替换：“现在”、计时器、任务编号、保留多少条已结束任务。
	now          func() time.Time
	after        afterFunc
	newID        func() (string, error)
	keepFinished int

	base   context.Context // 任务运行用的上下文；不用调用方的请求上下文，否则网页请求一结束任务就被取消
	cancel context.CancelFunc
	quit   chan struct{} // Stop 时关闭，让推迟中的任务不再等

	mu      sync.Mutex
	busy    map[string]bool // 正在排队或执行的任务名，保证同名不并发
	scheds  map[string]*schedule
	started bool
	stopped bool
	wg      sync.WaitGroup
}

// New 创建任务管理器。hub、mem 可以为空（为空时不推送、不检查内存）；c 为空时用默认时区；logger 为空用 slog.Default()。
func New(db *store.DB, c *clock.Clock, hub *events.Hub, mem MemoryFunc, logger *slog.Logger) *Manager {
	if c == nil {
		c = clock.New(nil)
	}
	if logger == nil {
		logger = slog.Default()
	}
	base, cancel := context.WithCancel(context.Background())
	return &Manager{
		db:           db,
		clk:          c,
		hub:          hub,
		mem:          mem,
		logger:       logger,
		now:          c.Now,
		after:        realAfterFunc,
		newID:        secret.RandomID,
		keepFinished: 5000,
		base:         base,
		cancel:       cancel,
		quit:         make(chan struct{}),
		busy:         map[string]bool{},
		scheds:       map[string]*schedule{},
	}
}

// validate 检查任务说明是否完整；缺任务名或缺执行函数属于调用方写错了。
func validate(job Job) error {
	if job.Name == "" {
		return errs.New(errs.CoreInvalidArgument, "任务没有名字", "请把日志发给我")
	}
	if job.Run == nil {
		return errs.New(errs.CoreInvalidArgument, "任务没有执行内容", "请把日志发给我").WithDetail("任务：" + job.Name)
	}
	return nil
}

// errStopped 是面板正在停止时拒绝新任务的错误。
func errStopped() error {
	return errs.New(errs.CoreConflict, "面板正在停止，暂时不能开始新任务", "请等面板重新启动后再试")
}

// errBusy 是同名任务正在进行时手动提交返回的错误。
func errBusy(name string) error {
	return errs.New(errs.CoreConflict, "这个操作正在进行，请等它完成", "").WithDetail("任务：" + name)
}

// reserve 占住任务名并登记一个进行中的协程；同名在跑或已停止时返回 core.conflict。
// wg.Add 必须和 stopped 检查在同一把锁里，Stop 之后才不会再有新的 Add 与 Wait 并发。
func (m *Manager) reserve(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return errStopped()
	}
	if m.busy[name] {
		return errBusy(name)
	}
	m.busy[name] = true
	m.wg.Add(1)
	return nil
}

// release 放开任务名并结束 reserve 登记的协程。
func (m *Manager) release(name string) {
	m.mu.Lock()
	delete(m.busy, name)
	m.mu.Unlock()
	m.wg.Done()
}

// progress 推送进度；没有推送中心时什么都不做。
func (m *Manager) progress(id, module, msg string) {
	if m.hub != nil {
		m.hub.Progress(id, module, msg)
	}
}
