package jobs

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/events"
	"github.com/meijia115/2027vpshub/internal/core/store"
)

// waitLimit 是测试等协程的总上限；正常情况下几毫秒就满足，不会真的等这么久。
const waitLimit = 5 * time.Second

// fakeTimer 是假的计时器：不会自己到点，由测试调用 fire 触发。
type fakeTimer struct {
	owner   *fakeTimers
	d       time.Duration
	f       func()
	stopped bool
	fired   bool
}

// Stop 和 time.Timer.Stop 一样：还没触发、没取消时返回 true。
func (t *fakeTimer) Stop() bool {
	t.owner.mu.Lock()
	defer t.owner.mu.Unlock()
	was := !t.stopped && !t.fired
	t.stopped = true
	return was
}

// fakeTimers 记下 Manager 设过的全部计时器。
type fakeTimers struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

func (fts *fakeTimers) after(d time.Duration, f func()) stopper {
	fts.mu.Lock()
	defer fts.mu.Unlock()
	t := &fakeTimer{owner: fts, d: d, f: f}
	fts.timers = append(fts.timers, t)
	return t
}

// active 返回时长为 d、还没触发也没取消的计时器个数。
func (fts *fakeTimers) active(d time.Duration) int {
	fts.mu.Lock()
	defer fts.mu.Unlock()
	n := 0
	for _, t := range fts.timers {
		if t.d == d && !t.stopped && !t.fired {
			n++
		}
	}
	return n
}

// fire 等到有一个时长为 d 的计时器，再在新协程里触发它（回调可能会执行很久，不能卡住测试）。
func (fts *fakeTimers) fire(t *testing.T, d time.Duration) {
	t.Helper()
	var ft *fakeTimer
	waitUntil(t, "等时长为 "+d.String()+" 的计时器", func() bool {
		fts.mu.Lock()
		defer fts.mu.Unlock()
		for _, x := range fts.timers {
			if x.d == d && !x.stopped && !x.fired {
				x.fired = true
				ft = x
				return true
			}
		}
		return false
	})
	go ft.f()
}

// waitUntil 带总上限地轮询，不用固定长时间 sleep。
func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("超时：%s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// box 是加锁的可变值，测试里改“现在”和面板时区时用，过得了 -race。
type box[T any] struct {
	mu sync.Mutex
	v  T
}

func (b *box[T]) get() T {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.v
}

func (b *box[T]) set(v T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.v = v
}

// lockedBuffer 是加锁的日志缓冲。
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// env 是一套测试环境：真 SQLite、假计时器、可改的“现在”和时区、可改的可用内存。
type env struct {
	m      *Manager
	db     *store.DB
	timers *fakeTimers
	now    *box[time.Time]
	zone   *box[string]
	memory *box[uint64]
	memErr *box[error]
	hub    *events.Hub
	log    *lockedBuffer
}

// startTime 是测试里的固定“现在”：北京时间 2026-12-16 04:00。
var startTime = time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, config.ForRoot(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	e := &env{
		db:     db,
		timers: &fakeTimers{},
		now:    &box[time.Time]{v: startTime},
		zone:   &box[string]{v: "Asia/Shanghai"},
		memory: &box[uint64]{v: 4096 * bytesPerMB},
		memErr: &box[error]{},
		hub:    events.NewHub(nil),
		log:    &lockedBuffer{},
	}
	c := clock.New(func() (string, error) { return e.zone.get(), nil })
	mem := func(context.Context) (uint64, error) { return e.memory.get(), e.memErr.get() }
	logger := slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.m = New(db, c, e.hub, mem, logger)
	e.m.now = e.now.get
	e.m.after = e.timers.after
	t.Cleanup(func() {
		sctx, cancel := context.WithTimeout(context.Background(), waitLimit)
		defer cancel()
		_ = e.m.Stop(sctx)
	})
	return e
}
