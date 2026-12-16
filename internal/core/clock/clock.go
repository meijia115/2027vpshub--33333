package clock

import (
	"time"
	_ "time/tzdata" // 把时区数据库打包进程序：最小化系统和 Windows 测试机上可能没有时区数据

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// DisplayLayout 是显示给人看的时间格式，例如 2026-12-16 09:20:00。
const DisplayLayout = "2006-01-02 15:04:05"

// ZoneFunc 返回面板时区名称，例如从设置项 settings.timezone 读取。
// clock 不导入 store，避免互相导入；由调用方把"取时区"的函数传进来。返回空字符串表示用默认时区。
type ZoneFunc func() (string, error)

// Clock 负责"存 UTC、显示和定时按面板时区"（需求 F1-10）。
type Clock struct {
	zone ZoneFunc
	now  func() time.Time
}

// New 创建一个时钟；zone 为 nil 时一律用默认时区 Asia/Shanghai。
func New(zone ZoneFunc) *Clock {
	return &Clock{zone: zone, now: time.Now}
}

// WithNow 返回一个用指定函数取当前时间的副本，给测试固定"现在"用。
func (c *Clock) WithNow(now func() time.Time) *Clock {
	cp := *c
	cp.now = now
	return &cp
}

// Now 返回当前时间（UTC）。数据库和接口里一律存 UTC（02 号第一节）。
func Now() time.Time {
	return time.Now().UTC()
}

// Now 返回这个时钟的当前时间（UTC）。
func (c *Clock) Now() time.Time {
	return c.now().UTC()
}

// LoadLocation 按名称取时区。名称为空时用默认时区；名称无效时退回 Asia/Shanghai，
// 同时返回 clock.invalid_timezone，调用方可以记日志或提示用户，但程序照常运行，不会崩溃。
func LoadLocation(name string) (*time.Location, error) {
	if name == "" {
		return defaultLocation(), nil
	}
	// "Local" 表示服务器自己的时区设置，面板时区必须明确写成 IANA 名称，所以不接受它。
	if name != "Local" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, nil
		}
	}
	return defaultLocation(), errs.New(errs.ClockInvalidTimezone, "", "").WithDetail("时区名称：" + name)
}

// defaultLocation 返回默认时区。时区数据已打包进程序，按理不会失败；万一失败退回 UTC，保证不崩溃。
func defaultLocation() *time.Location {
	loc, err := time.LoadLocation(config.DefaultTimezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// Location 返回面板时区。取时区失败或名称无效时退回默认时区，并返回错误说明原因。
func (c *Clock) Location() (*time.Location, error) {
	if c.zone == nil {
		return defaultLocation(), nil
	}
	name, err := c.zone()
	if err != nil {
		return defaultLocation(), errs.Wrap(err, errs.ClockInvalidTimezone, "读取面板时区失败，已改用北京时间（Asia/Shanghai）", "")
	}
	return LoadLocation(name)
}

// Format 把时间换成面板时区显示。显示不能因为时区设置坏了就失败，所以这里出错时直接用默认时区。
func (c *Clock) Format(t time.Time) string {
	// 时区无效时 Location 已经退回默认时区，错误只用于提示，这里只管显示。
	loc, _ := c.Location()
	return t.In(loc).Format(DisplayLayout)
}

// NextDaily 按面板时区计算 after 之后下一个"每天 hour:minute"的时刻，返回 UTC 时间（给 jobs 定时用）。
// 时区设置无效时按默认时区计算；hour、minute 超出范围时返回 clock.invalid_schedule。
func (c *Clock) NextDaily(after time.Time, hour, minute int) (time.Time, error) {
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return time.Time{}, errs.New(errs.ClockInvalidSchedule, "", "")
	}
	// 时区无效时 Location 已经退回默认时区，定时照常按默认时区进行，不因为设置坏了而停掉。
	loc, _ := c.Location()
	a := after.In(loc)
	next := time.Date(a.Year(), a.Month(), a.Day(), hour, minute, 0, 0, loc)
	if !next.After(a) {
		next = time.Date(a.Year(), a.Month(), a.Day()+1, hour, minute, 0, 0, loc)
	}
	return next.UTC(), nil
}

// FormatUTC 把时间换成存数据库用的 RFC 3339 UTC 文字，例如 2026-12-16T01:20:00Z。
func FormatUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// ParseUTC 解析数据库里的 RFC 3339 时间，结果一律是 UTC。
func ParseUTC(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, errs.Wrap(err, errs.CoreInvalidArgument, "时间格式不对", "时间要写成 RFC 3339 格式，例如 2026-12-16T01:20:00Z")
	}
	return t.UTC(), nil
}
