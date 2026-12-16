package guard

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/events"
	"github.com/meijia115/2027vpshub/internal/core/store"
)

var baseNow = time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)

// lockedBuffer 是加锁的日志缓冲：计时器回调在别的协程里写日志，不加锁过不了 -race。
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

// fakeClock 是可以手动拨动的“现在”。
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// fakeTimer 是手动触发的计时器：绝不自己到点，测试里不用真等 30 秒。
type fakeTimer struct {
	d       time.Duration
	f       func()
	stopped bool
	fired   bool
}

type fakeTimers struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

func (ft *fakeTimers) afterFunc(d time.Duration, f func()) stopper {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &fakeTimer{d: d, f: f}
	ft.timers = append(ft.timers, t)
	return &fakeStop{ft: ft, t: t}
}

type fakeStop struct {
	ft *fakeTimers
	t  *fakeTimer
}

func (s *fakeStop) Stop() bool {
	s.ft.mu.Lock()
	defer s.ft.mu.Unlock()
	was := !s.t.stopped && !s.t.fired
	s.t.stopped = true
	return was
}

// fireAll 触发所有还没停、没触发过的计时器（模拟到点），返回触发了几个。回调在调用方协程里执行，不持有任何锁。
func (ft *fakeTimers) fireAll() int {
	ft.mu.Lock()
	var due []*fakeTimer
	for _, t := range ft.timers {
		if !t.stopped && !t.fired {
			t.fired = true
			due = append(due, t)
		}
	}
	ft.mu.Unlock()
	for _, t := range due {
		t.f()
	}
	return len(due)
}

// count 返回一共启动过几个计时器（包括已停、已触发的）。
func (ft *fakeTimers) count() int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return len(ft.timers)
}

// last 返回最后一个计时器的时长和是否已停。
func (ft *fakeTimers) last(t *testing.T) (time.Duration, bool) {
	t.Helper()
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.timers) == 0 {
		t.Fatal("没有启动过计时器")
	}
	x := ft.timers[len(ft.timers)-1]
	return x.d, x.stopped
}

// fakeFirewall 是 T-02 的假防火墙：一段加锁的文字。Apply 改它，Restore 按快照原样还原。
// saved 是“硬盘上的设置”：Persist 把当前生效的 rules 存进去。
type fakeFirewall struct {
	mu       sync.Mutex
	rules    string
	restores int
	fail     error
	saved    string
	saves    int
	saveFail error
}

func (f *fakeFirewall) get() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rules
}

func (f *fakeFirewall) set(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = s
}

func (f *fakeFirewall) restoreCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.restores
}

// persist 是 Kind.Persist：只依赖“系统当前状态”，把正在生效的 rules 存到“硬盘”。
func (f *fakeFirewall) persist(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves++
	if f.saveFail != nil {
		return f.saveFail
	}
	f.saved = f.rules
	return nil
}

func (f *fakeFirewall) saveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saves
}

func (f *fakeFirewall) savedRules() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saved
}

func (f *fakeFirewall) restore(_ context.Context, snapshot string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restores++
	if f.fail != nil {
		return f.fail
	}
	f.rules = snapshot
	return nil
}

// harness 是一套测试环境：一个 Guard、它的假时钟、假计时器（倒计时和写库重试分开）、事件通道和日志。
type harness struct {
	g       *Guard
	db      *store.DB
	clock   *fakeClock
	timers  *fakeTimers
	retries *fakeTimers
	events  <-chan events.Event
	logs    *lockedBuffer
}

// openDB 在临时目录打开真的 SQLite；测试结束前关闭，否则 Windows 上 t.TempDir 删不掉。
func openDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), config.ForRoot(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newHarness 在 db 上新建一个 Guard（同一个 db 再建一个就是“模拟重启”）。
func newHarness(t *testing.T, db *store.DB, start time.Time) *harness {
	t.Helper()
	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	hub := events.NewHub(logger)
	ch, cancel, err := hub.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	h := &harness{db: db, clock: &fakeClock{t: start}, timers: &fakeTimers{}, retries: &fakeTimers{}, events: ch, logs: logs}
	h.g = New(db, clock.New(nil), hub, logger)
	h.g.now = h.clock.now
	h.g.afterFunc = h.timers.afterFunc
	h.g.retryAfter = h.retries.afterFunc
	return h
}

// fakeSnapshot 是改前快照，带一个假秘密，用来检查它不会以明文出现在库里、日志里、事件里。
const fakeSnapshot = "allow 22/tcp\nallow 443/tcp from 192.0.2.10\n# FAKE_SECRET_snapshot_key"

// register 登记一个用假防火墙恢复、保存的类型，返回这面假防火墙（初始内容 = fakeSnapshot）。
func (h *harness) register(t *testing.T, kind string) *fakeFirewall {
	t.Helper()
	fw := &fakeFirewall{rules: fakeSnapshot}
	if err := h.g.RegisterKind(Kind{Name: kind, Restore: fw.restore, Persist: fw.persist}); err != nil {
		t.Fatal(err)
	}
	return fw
}

// spec 返回一个把假防火墙改成 changed 的改动。
func spec(kind string, fw *fakeFirewall, changed string) Spec {
	return Spec{
		Kind:     kind,
		Snapshot: fw.get(),
		Apply: func(context.Context) error {
			fw.set(changed)
			return nil
		},
	}
}

// begin 执行 Begin 并要求成功。
func (h *harness) begin(t *testing.T, s Spec) Pending {
	t.Helper()
	p, err := h.g.Begin(context.Background(), s)
	if err != nil {
		t.Fatalf("Begin 应该成功：%v", err)
	}
	return p
}

// waitEvent 等一条指定类型的事件，跳过其他类型；最多等 5 秒。
func (h *harness) waitEvent(t *testing.T, typ string) events.Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-h.events:
			if e.Type == typ {
				return e
			}
		case <-deadline:
			t.Fatalf("等了 5 秒没有收到 %s 事件", typ)
			return events.Event{}
		}
	}
}

// waitFor 每隔几毫秒检查一次 cond，最多等 2 秒（只用于等后台协程收尾，正常几毫秒就满足）。
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("等了 2 秒仍没有%s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// block 返回一个让回调一直卡住的通道，测试结束时自动放开（避免协程泄漏到别的测试）；release 可提前放开，可重复调用。
func block(t *testing.T) (wait <-chan struct{}, release func()) {
	t.Helper()
	ch := make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	return ch, release
}

// guardRow 是 core_guard 里的一行，测试检查用。
type guardRow struct {
	token, kind, snapshotEnc, deadline, status, reason string
}

// lastRow 读出某类型最新的一行。
func lastRow(t *testing.T, db *store.DB, kind string) guardRow {
	t.Helper()
	var r guardRow
	err := db.QueryRow(context.Background(), `SELECT token, kind, snapshot_enc, deadline_at, status, reason FROM core_guard WHERE kind = ? ORDER BY id DESC LIMIT 1`, kind).
		Scan(&r.token, &r.kind, &r.snapshotEnc, &r.deadline, &r.status, &r.reason)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// mustCode 检查错误编号。
func mustCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("应该返回 %s，实际成功了", code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("应该返回 %s，实际：%v", code, err)
	}
}

// mustNotContain 检查文字里没有指定内容（令牌、快照里的秘密）。
func mustNotContain(t *testing.T, where, s, bad string) {
	t.Helper()
	if bad != "" && strings.Contains(s, bad) {
		t.Fatalf("%s 里不应该出现 %q：%s", where, bad, s)
	}
}

// errFake 是回调返回的普通错误。
var errFake = errors.New("fake failure FAKE_SECRET_cb_detail")
