package events

import (
	"log/slog"
	"sync"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// 事件类型，只有这 5 种（02 号第十节）。网页按类型决定怎么显示，所以不允许各模块自己发明新类型。
const (
	TypeTaskProgress  = "task.progress"
	TypeTaskDone      = "task.done"
	TypeGuardPending  = "guard.pending"
	TypeGuardReverted = "guard.reverted"
	TypeAlert         = "alert"
)

// BufferSize 是每个订阅者通道的缓冲条数；MaxSubscribers 是同时订阅的上限。
// 上限是为了防止网页反复刷新、连接没断干净时订阅者越积越多，把内存吃光。
const (
	BufferSize     = 64
	MaxSubscribers = 32
)

// Event 是推送给网页的一条事件。前 5 个字段按 02 号第十节固定输出，其余字段只有用到时才出现。
type Event struct {
	Type    string       `json:"type"`
	TaskID  string       `json:"task_id"`
	Module  string       `json:"module"`
	Message string       `json:"message"`
	Time    string       `json:"time"`
	OK      *bool        `json:"ok,omitempty"`
	Error   *errs.Public `json:"error,omitempty"`
	Seconds int          `json:"seconds,omitempty"`
	Reason  string       `json:"reason,omitempty"`
}

// validType 判断事件类型是不是 02 号第十节登记的 5 种之一。
func validType(t string) bool {
	switch t {
	case TypeTaskProgress, TypeTaskDone, TypeGuardPending, TypeGuardReverted, TypeAlert:
		return true
	}
	return false
}

// subscriber 是一个订阅者。通道只在 Hub.mu 锁住时发送和关闭，所以不会向已关闭的通道发送。
type subscriber struct {
	ch chan Event
}

// Hub 把事件同时发给所有订阅者（例如每个打开的网页一个）。
type Hub struct {
	mu     sync.Mutex
	subs   map[*subscriber]struct{}
	logger *slog.Logger
	now    func() time.Time
}

// NewHub 创建推送中心；logger 为空时用 slog.Default()。
func NewHub(logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{subs: map[*subscriber]struct{}{}, logger: logger, now: clock.Now}
}

// Subscribe 登记一个订阅者，返回只读通道和取消函数。
// 取消后通道会被关闭；取消函数可以重复调用，不会出错。订阅者已满时返回 core.conflict。
func (h *Hub) Subscribe() (<-chan Event, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) >= MaxSubscribers {
		return nil, nil, errs.New(errs.CoreConflict, "同时打开的实时进度连接太多了", "请关闭多余的面板页面后刷新")
	}
	s := &subscriber{ch: make(chan Event, BufferSize)}
	h.subs[s] = struct{}{}
	cancel := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		// 用 map 里还在不在来判断是否已取消：发送和关闭都在同一把锁里，所以关闭后不可能再被发送。
		if _, ok := h.subs[s]; ok {
			delete(h.subs, s)
			close(s.ch)
		}
	}
	return s.ch, cancel, nil
}

// Publish 把事件发给所有订阅者。type 只接受 5 种标准类型，否则返回 core.invalid_argument。
// 发送永远不阻塞：某个订阅者的通道满了，就丢掉它最旧的一条再放新的，不拖慢其他订阅者和发布方。
func (h *Hub) Publish(e Event) error {
	if !validType(e.Type) {
		return errs.New(errs.CoreInvalidArgument, "事件类型不对", "").WithDetail("type=" + e.Type)
	}
	if e.Time == "" {
		e.Time = clock.FormatUTC(h.now())
	}
	// 网页上的文字可能被截图外传，所以发出前一律打码（宪法第 23 条）。
	// 任务编号和模块名本来不会含秘密，但发错了的代价太大，所以也一并打码。
	e.TaskID = secret.Redact(e.TaskID)
	e.Module = secret.Redact(e.Module)
	e.Message = secret.Redact(e.Message)
	e.Reason = secret.Redact(e.Reason)
	if e.Error != nil {
		p := errs.Public{Code: e.Error.Code, What: secret.Redact(e.Error.What), Fix: secret.Redact(e.Error.Fix)}
		e.Error = &p
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		h.send(s, e)
	}
	return nil
}

// send 在锁内向一个订阅者非阻塞地发送；通道满时先丢最旧的一条。
// 只有持锁的发布方会往通道里放东西，所以丢掉一条后一定放得进去；再失败也只丢这条，不阻塞。
func (h *Hub) send(s *subscriber, e Event) {
	select {
	case s.ch <- e:
		return
	default:
	}
	select {
	case <-s.ch:
	default:
	}
	select {
	case s.ch <- e:
	default:
	}
	h.logger.Debug("实时进度订阅者太慢，已丢掉最旧的一条事件", "type", e.Type, "task_id", secret.Redact(e.TaskID))
}

// Progress 推送一条任务进度（task.progress）。message 是给人看的中文说明。
func (h *Hub) Progress(taskID, module, message string) {
	// 类型是固定的标准类型，Publish 不会出错，所以忽略返回值。
	_ = h.Publish(Event{Type: TypeTaskProgress, TaskID: taskID, Module: module, Message: message})
}

// Done 推送任务完成（task.done）。err 为 nil 表示成功；失败时只带 errs.ToPublic 的三项，绝不带 Detail。
func (h *Hub) Done(taskID, module string, err error) {
	ok := err == nil
	e := Event{Type: TypeTaskDone, TaskID: taskID, Module: module, OK: &ok, Message: "已完成"}
	if err != nil {
		p := errs.ToPublic(err)
		e.Error = &p
		e.Message = p.What
	}
	_ = h.Publish(e)
}

// GuardPending 推送危险改动正在等确认（guard.pending）：kind 填进 Module，seconds 是剩余秒数。
// 故意不带确认令牌：事件会发给所有打开的网页，令牌只能从 guard.Begin 的返回值里拿一次。
func (h *Hub) GuardPending(kind string, seconds int) {
	_ = h.Publish(Event{Type: TypeGuardPending, Module: kind, Seconds: seconds, Message: "改动已生效，请在倒计时结束前确认保留"})
}

// GuardReverted 推送危险改动已恢复原来的设置（guard.reverted），reason 是恢复的原因。
func (h *Hub) GuardReverted(kind, reason string) {
	_ = h.Publish(Event{Type: TypeGuardReverted, Module: kind, Reason: reason, Message: "已恢复原来的设置"})
}

// Alert 推送一条需要人工处理的提醒（alert），例如自动恢复失败。
func (h *Hub) Alert(message string) {
	_ = h.Publish(Event{Type: TypeAlert, Message: message})
}
