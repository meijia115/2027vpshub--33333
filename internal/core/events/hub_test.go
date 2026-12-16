package events

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

var fixedNow = time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)

// newTestHub 返回固定“现在”的推送中心和日志缓冲。
func newTestHub(t *testing.T) (*Hub, *lockedBuffer) {
	t.Helper()
	logger, buf := newTestLogger(t)
	h := NewHub(logger)
	h.now = func() time.Time { return fixedNow }
	return h, buf
}

func subscribe(t *testing.T, h *Hub) (<-chan Event, func()) {
	t.Helper()
	ch, cancel, err := h.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	return ch, cancel
}

func recv(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case e := <-ch:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("等了 5 秒没有收到事件")
	}
	return Event{}
}

func TestNewHubDefaultLogger(t *testing.T) {
	if h := NewHub(nil); h.logger == nil {
		t.Fatal("logger 为空时应该用 slog.Default()")
	}
}

func TestProgressDeliversToAllSubscribers(t *testing.T) {
	h, _ := newTestHub(t)
	a, _ := subscribe(t, h)
	b, _ := subscribe(t, h)
	h.Progress("t1", "appstore", "正在下载（3/5）")
	for _, ch := range []<-chan Event{a, b} {
		e := recv(t, ch)
		if e.Type != TypeTaskProgress || e.TaskID != "t1" || e.Module != "appstore" || e.Message != "正在下载（3/5）" {
			t.Fatalf("事件内容不对：%+v", e)
		}
		if e.Time != "2026-12-16T01:20:00Z" {
			t.Fatalf("时间应为 UTC RFC 3339：%q", e.Time)
		}
	}
}

func TestEventJSONFieldNames(t *testing.T) {
	b, err := json.Marshal(Event{Type: TypeTaskProgress, TaskID: "t1", Module: "m", Message: "x", Time: "2026-12-16T01:20:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"task.progress","task_id":"t1","module":"m","message":"x","time":"2026-12-16T01:20:00Z"}`
	if string(b) != want {
		t.Fatalf("JSON 不对：%s", b)
	}
}

func TestPublishRejectsUnknownType(t *testing.T) {
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	err := h.Publish(Event{Type: "task.unknown"})
	if !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("未知类型应返回 core.invalid_argument：%v", err)
	}
	select {
	case e := <-ch:
		t.Fatalf("未知类型不应发出：%+v", e)
	default:
	}
}

func TestPublishKeepsGivenTimeAndRedacts(t *testing.T) {
	const fake = "FAKE_SECRET_hub_reason_123"
	secret.RegisterRedact(fake)
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	pub := errs.Public{Code: "x.y", What: "w" + fake, Fix: "f" + fake}
	e := Event{Type: TypeGuardReverted, Time: "2026-01-01T00:00:00Z", Reason: "原因" + fake, Message: fake, Error: &pub}
	if err := h.Publish(e); err != nil {
		t.Fatal(err)
	}
	got := recv(t, ch)
	b, _ := json.Marshal(got)
	mustNotContain(t, string(b), fake)
	if got.Time != "2026-01-01T00:00:00Z" || got.Reason != "原因"+secret.Mask {
		t.Fatalf("事件内容不对：%+v", got)
	}
	if pub.What != "w"+fake {
		t.Fatal("不应修改调用方传进来的错误")
	}
}

func TestDoneSuccess(t *testing.T) {
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	h.Done("t1", "appstore", nil)
	e := recv(t, ch)
	if e.Type != TypeTaskDone || e.OK == nil || !*e.OK || e.Error != nil {
		t.Fatalf("成功事件不对：%+v", e)
	}
}

func TestDoneFailureHasNoDetail(t *testing.T) {
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	h.Done("t1", "appstore", errs.New(errs.FetchChecksumMismatch, "", "").WithDetail("technical-detail-xyz"))
	e := recv(t, ch)
	if e.OK == nil || *e.OK || e.Error == nil || e.Error.Code != errs.FetchChecksumMismatch {
		t.Fatalf("失败事件不对：%+v", e)
	}
	b, _ := json.Marshal(e)
	mustNotContain(t, string(b), "technical-detail-xyz")
	h.Done("t2", "appstore", errors.New("plain english error"))
	e = recv(t, ch)
	if e.Error == nil || e.Error.Code != errs.CoreInternal {
		t.Fatalf("普通错误应显示成 core.internal：%+v", e)
	}
	b, _ = json.Marshal(e)
	mustNotContain(t, string(b), "plain english")
}

func TestSlowSubscriberDropsOldest(t *testing.T) {
	h, buf := newTestHub(t)
	slow, _ := subscribe(t, h)
	total := BufferSize + 10
	finished := make(chan struct{})
	go func() {
		for i := 0; i < total; i++ {
			h.Progress("t1", "m", fmt.Sprint(i))
		}
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("慢订阅者拖住了发布")
	}
	if len(slow) != BufferSize {
		t.Fatalf("通道里应留 %d 条，实际 %d", BufferSize, len(slow))
	}
	if e := <-slow; e.Message != "10" {
		t.Fatalf("应丢掉最旧的 10 条，第一条应为 10，实际 %q", e.Message)
	}
	mustContain(t, buf.String(), "丢掉最旧")
}

func TestSlowSubscriberDoesNotBlockOthers(t *testing.T) {
	h, _ := newTestHub(t)
	subscribe(t, h) // 这个订阅者从来不读
	fast, _ := subscribe(t, h)
	for i := 0; i < BufferSize*4; i++ {
		h.Progress("t1", "m", fmt.Sprint(i))
		if e := recv(t, fast); e.Message != fmt.Sprint(i) {
			t.Fatalf("快订阅者应按顺序收到全部事件：%q", e.Message)
		}
	}
}

func TestCancelClosesAndStopsDelivery(t *testing.T) {
	h, _ := newTestHub(t)
	ch, cancel := subscribe(t, h)
	other, _ := subscribe(t, h)
	cancel()
	cancel() // 重复取消不出错
	h.Progress("t1", "m", "after")
	if _, ok := <-ch; ok {
		t.Fatal("取消后通道应关闭且收不到新事件")
	}
	if e := recv(t, other); e.Message != "after" {
		t.Fatalf("其他订阅者应照常收到：%+v", e)
	}
}

func TestSubscribeLimit(t *testing.T) {
	h, _ := newTestHub(t)
	var cancels []func()
	for i := 0; i < MaxSubscribers; i++ {
		_, c := subscribe(t, h)
		cancels = append(cancels, c)
	}
	if _, _, err := h.Subscribe(); !errs.Is(err, errs.CoreConflict) {
		t.Fatalf("超过上限应返回 core.conflict：%v", err)
	}
	cancels[0]()
	if _, c, err := h.Subscribe(); err != nil {
		t.Fatalf("取消一个后应能再订阅：%v", err)
	} else {
		t.Cleanup(c)
	}
}

func TestConcurrentPublishAndCancel(t *testing.T) {
	h, _ := newTestHub(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				h.Progress("t", "m", "x")
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				ch, cancel, err := h.Subscribe()
				if err != nil {
					continue
				}
				select {
				case <-ch:
				default:
				}
				cancel()
			}
		}()
	}
	wg.Wait()
}

func TestGuardPendingEvent(t *testing.T) {
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	h.GuardPending("firewall", 30)
	e := recv(t, ch)
	if e.Type != TypeGuardPending || e.Module != "firewall" || e.Seconds != 30 || e.Message == "" {
		t.Fatalf("guard.pending 内容不对：%+v", e)
	}
	if e.TaskID != "" || e.Reason != "" || e.Error != nil {
		t.Fatalf("guard.pending 不应带多余字段（尤其不能带令牌）：%+v", e)
	}
}

func TestGuardRevertedEventRedacts(t *testing.T) {
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	secret.RegisterRedact("FAKE_SECRET_guard_reason")
	h.GuardReverted("edge", "原因 FAKE_SECRET_guard_reason")
	e := recv(t, ch)
	if e.Type != TypeGuardReverted || e.Module != "edge" || e.Message == "" {
		t.Fatalf("guard.reverted 内容不对：%+v", e)
	}
	mustContain(t, e.Reason, "原因")
	mustNotContain(t, e.Reason, "FAKE_SECRET_guard_reason")
}

func TestAlertEventRedacts(t *testing.T) {
	h, _ := newTestHub(t)
	ch, _ := subscribe(t, h)
	secret.RegisterRedact("FAKE_SECRET_alert_value")
	h.Alert("自动恢复失败 FAKE_SECRET_alert_value")
	e := recv(t, ch)
	if e.Type != TypeAlert || e.Module != "" {
		t.Fatalf("alert 内容不对：%+v", e)
	}
	mustContain(t, e.Message, "自动恢复失败")
	mustNotContain(t, e.Message, "FAKE_SECRET_alert_value")
}
