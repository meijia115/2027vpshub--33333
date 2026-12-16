package guard

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/events"
	"github.com/meijia115/2027vpshub/internal/core/store"
)

// 倒计时和各回调的时间限制（需求 F1-07）。回调超时后 guard 不再等它、按失败处理，但它可能仍在后台跑完，
// 所以 Restore 必须能覆盖 Apply 的结果、且能重复执行（见 README“给调用方的要求”）。
// Apply、SelfCheck 超时后，guard 会等回调真正结束再恢复一次，之后才放开这个类型（见 abortSlow）。
const (
	DefaultTimeout = 30 * time.Second // Spec.Timeout 为 0 时用它
	MinTimeout     = 30 * time.Second // 再短的话网页来不及点确认
	MaxTimeout     = 60 * time.Second // 面板迁 443 要换域名打开，最长给 60 秒；重启后接着倒计时也最多再等这么久
	ApplyLimit     = 60 * time.Second // Apply 最多等这么久，超过按应用失败恢复
	SelfCheckLimit = 30 * time.Second // SelfCheck 最多等这么久，超过按自检不通过恢复
	RestoreLimit   = 60 * time.Second // 一次恢复最多等这么久，超过算恢复失败
	PersistLimit   = 60 * time.Second // 确认后保存到硬盘最多等这么久，超过算保存失败
	TokenBytes     = 32               // 令牌 = 32 个随机字节 = 64 位十六进制
)

// core_guard.status 只有这 4 种（001 建表脚本的 CHECK 约束）。
const (
	StatusPending   = "pending"
	StatusConfirmed = "confirmed"
	StatusReverted  = "reverted"
	StatusFailed    = "failed"
)

// 推送给网页的 alert 提醒，都是固定文字，告诉人下一步怎么做：
// AlertMessage 是自动恢复失败；AlertResumeMessage 是启动时没能读出上次未完成的改动；
// AlertPersistMessage 是确认后没能保存到硬盘；AlertRecordMessage 是设置已恢复、但多次没能记进数据库。
const (
	AlertMessage        = "自动恢复失败，请用 SSH 登录服务器执行 vps firewall-reset 或 vps xray-reset"
	AlertResumeMessage  = "没能检查上次未完成的危险改动，请用 SSH 执行 vps firewall-reset 或 vps xray-reset 确认"
	AlertPersistMessage = "设置已保留，但没能保存到硬盘，服务器重启后会回到原来的设置，请把日志发给我"
	AlertRecordMessage  = "已恢复原来的设置，但没能记进数据库，请检查硬盘空间后重启面板（重启后会再恢复一次）"
)

// 写进 core_guard.reason 和 guard.reverted 事件的原因。全部是固定文字，
// 故意不拼接回调返回的错误原文：那些文字可能带着快照里的秘密，只进打码后的日志。
// reasonUnsaved 是“已确认、还没保存到硬盘”的标记，Resume 靠它找出需要补存的行。
const (
	reasonApplyFailed    = "改动没能生效，已恢复原来的设置"
	reasonSelfcheck      = "改动后自检不通过，已自动恢复原来的设置"
	reasonDeadlineFailed = "没能记下确认倒计时，已恢复原来的设置"
	reasonManual         = "已按你的要求立即恢复原来的设置"
	reasonResumeExpired  = "面板重启时已过确认截止时间，已自动恢复"
	reasonUnknownKind    = "自动恢复失败：没有登记这个危险改动类型"
	reasonDecryptFailed  = "自动恢复失败：改前快照解不开"
	reasonRestoreError   = "自动恢复失败：恢复函数返回错误"
	reasonRestorePanic   = "自动恢复失败：恢复时程序崩溃"
	reasonRestoreSlow    = "自动恢复失败：超过 60 秒没有完成"
	reasonPersistFailed  = "设置已保留，但没能保存到硬盘，服务器重启后会回到原来的设置"
	reasonUnsaved        = "待落盘"
)

// finalRetryDelays 是“恢复成功但没能记进库”后重试写库的间隔：越来越长，共 5 次，给硬盘或数据库一点时间缓过来。
var finalRetryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}

// reasonTimeout 返回倒计时到点的原因，例如“30 秒内没有确认，已自动恢复”。
func reasonTimeout(d time.Duration) string {
	secs := int(d / time.Second)
	return strconv.Itoa(secs) + " 秒内没有确认，已自动恢复"
}

// Kind 是一种危险改动（例如 "firewall"、"edge"、"panel_443"），每种登记一次。
// Restore 按改前快照恢复原样，必须能重复执行；Persist 可选，把“当前正在生效的设置”保存到硬盘。
// 面板重启后没有 Begin 时的闭包，两者都只能依赖快照和系统当前状态：重启后恢复靠 Restore，重启后才确认的改动靠 Persist 落盘。
type Kind struct {
	Name    string
	Restore func(ctx context.Context, snapshot string) error
	Persist func(ctx context.Context) error
}

// Spec 是一次危险改动。
type Spec struct {
	Kind      string
	Timeout   time.Duration                   // 0 = 30 秒；只允许 30～60 秒
	Snapshot  string                          // 改前快照（可能含秘密，加密存库）
	Apply     func(ctx context.Context) error // 真正去改
	SelfCheck func(ctx context.Context) error // 改后自己检查能不能连通；nil 表示不检查
	Persist   func(ctx context.Context) error // 确认保留后才执行的持久化落盘；nil 表示用 Kind.Persist
}

// Pending 是一个正在等确认的改动。Token 只在 Begin 的返回值里出现一次，Active 返回的副本里永远为空。
// 打印或写日志时令牌一律显示为 ******（见 pending.go）。
type Pending struct {
	Kind     string
	Token    string
	Deadline time.Time
}

// stopper 是计时器能停下来的那部分，*time.Timer 满足它；测试换成手动触发的假计时器。
type stopper interface {
	Stop() bool
}

// 内存里一个改动所处的阶段。阶段只在 Guard.mu 锁住时改，确认、立即恢复、倒计时到点三者靠它抢“谁先到”，
// 再由数据库条件更新（WHERE status='pending'）做第二道保险。
// stateApplying：Begin 第 2～5 步，还不能确认；statePending：倒计时中；
// stateConfirming：已被 Confirm 抢到（落盘做完才放开）；stateReverting：已被恢复流程抢到；
// stateHeld：Resume 读出来、等类型登记的挂起行，不倒计时、不能确认，但同类型的 Begin 会被挡住。
const (
	stateApplying = iota
	statePending
	stateConfirming
	stateReverting
	stateHeld
)

// entry 是内存里的一个未结束改动。snapshot 是明文，只在内存里，恢复要用；decErr 是挂起行解密快照的结果。
type entry struct {
	id        int64
	kind      string
	tokenHash string
	snapshot  string
	decErr    error
	timeout   time.Duration
	deadline  time.Time
	state     int
	timer     stopper
	restore   func(ctx context.Context, snapshot string) error
	persist   func(ctx context.Context) error
}

// Guard 管理全部危险改动。一个面板进程只建一个。
type Guard struct {
	db     *store.DB
	hub    *events.Hub
	logger *slog.Logger

	now            func() time.Time
	afterFunc      func(d time.Duration, f func()) stopper
	retryAfter     func(d time.Duration, f func()) stopper
	applyLimit     time.Duration
	selfCheckLimit time.Duration
	restoreLimit   time.Duration
	persistLimit   time.Duration

	// mu 保护下面全部字段。active 按类型放未结束的改动：Begin 中途的、等确认的、恢复超时后恢复函数还没退出的，
	// 以及 Resume 挂起等类型登记的，所以同类型的 Begin 一定会被挡住。seen 是本进程处理过的行编号，同一行只处理一次；
	// unsaved 是重启前“已确认、待落盘”的行编号，按类型等登记后补调 Kind.Persist；sealed 表示启动流程已经封口。
	mu      sync.Mutex
	kinds   map[string]Kind
	active  map[string]*entry
	seen    map[int64]bool
	unsaved map[string][]int64
	sealed  bool
}

// New 创建 Guard。c 为空时用系统时间；hub 为空时建一个没有订阅者的推送中心；logger 为空时用 slog.Default()。
func New(db *store.DB, c *clock.Clock, hub *events.Hub, logger *slog.Logger) *Guard {
	if logger == nil {
		logger = slog.Default()
	}
	if hub == nil {
		hub = events.NewHub(logger)
	}
	now := clock.Now
	if c != nil {
		now = c.Now
	}
	timer := func(d time.Duration, f func()) stopper { return time.AfterFunc(d, f) }
	return &Guard{
		db:             db,
		hub:            hub,
		logger:         logger,
		now:            now,
		afterFunc:      timer,
		retryAfter:     timer,
		applyLimit:     ApplyLimit,
		selfCheckLimit: SelfCheckLimit,
		restoreLimit:   RestoreLimit,
		persistLimit:   PersistLimit,
		kinds:          map[string]Kind{},
		active:         map[string]*entry{},
		seen:           map[int64]bool{},
		unsaved:        map[string][]int64{},
	}
}
