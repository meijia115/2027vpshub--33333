package clock

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// fixed 返回一个固定"现在"的函数：2026-12-16T01:20:00Z（北京时间 09:20）。
func fixed() func() time.Time {
	t := time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)
	return func() time.Time { return t }
}

func zone(name string) ZoneFunc {
	return func() (string, error) { return name, nil }
}

func TestNowIsUTC(t *testing.T) {
	if Now().Location() != time.UTC {
		t.Fatal("Now() 应该返回 UTC 时间")
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	c := New(nil).WithNow(func() time.Time { return time.Date(2026, 12, 16, 9, 20, 0, 0, shanghai) })
	got := c.Now()
	if got.Location() != time.UTC || got.Hour() != 1 {
		t.Fatalf("Clock.Now() 应该换成 UTC：%v", got)
	}
	if New(nil).Now().Location() != time.UTC {
		t.Fatal("默认时钟的 Now() 也应该是 UTC")
	}
}

func TestFormatDefaultTimezone(t *testing.T) {
	ts := time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)
	if got := New(nil).Format(ts); got != "2026-12-16 09:20:00" {
		t.Fatalf("默认按北京时间显示，实际：%q", got)
	}
	if got := New(zone("")).Format(ts); got != "2026-12-16 09:20:00" {
		t.Fatalf("时区为空时应该用北京时间，实际：%q", got)
	}
}

func TestFormatOtherTimezone(t *testing.T) {
	ts := time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)
	if got := New(zone("America/New_York")).Format(ts); got != "2026-12-15 20:20:00" {
		t.Fatalf("纽约时间显示不对：%q", got)
	}
	if got := New(zone("UTC")).Format(ts); got != "2026-12-16 01:20:00" {
		t.Fatalf("UTC 显示不对：%q", got)
	}
	// 夏令时期间（7 月）纽约比 UTC 慢 4 小时，证明没有写死时差。
	summer := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	if got := New(zone("America/New_York")).Format(summer); got != "2026-07-01 08:00:00" {
		t.Fatalf("夏令时显示不对：%q", got)
	}
}

func TestInvalidTimezoneFallsBack(t *testing.T) {
	c := New(zone("Mars/Olympus"))
	loc, err := c.Location()
	if !errs.Is(err, errs.ClockInvalidTimezone) {
		t.Fatalf("无效时区应该返回 clock.invalid_timezone：%v", err)
	}
	if loc.String() != "Asia/Shanghai" {
		t.Fatalf("无效时区应该退回 Asia/Shanghai：%s", loc)
	}
	ts := time.Date(2026, 12, 16, 1, 20, 0, 0, time.UTC)
	if got := c.Format(ts); got != "2026-12-16 09:20:00" {
		t.Fatalf("无效时区时应该按北京时间显示：%q", got)
	}
	for _, bad := range []string{"Local", "../etc/passwd", "/etc/localtime"} {
		loc, err := LoadLocation(bad)
		if !errs.Is(err, errs.ClockInvalidTimezone) || loc.String() != "Asia/Shanghai" {
			t.Fatalf("%q 应该被拒绝并退回北京时间：%v %v", bad, loc, err)
		}
	}
}

func TestZoneFuncError(t *testing.T) {
	c := New(func() (string, error) { return "", errors.New("数据库读不出来") })
	loc, err := c.Location()
	if !errs.Is(err, errs.ClockInvalidTimezone) || loc.String() != "Asia/Shanghai" {
		t.Fatalf("读取时区失败时应该退回北京时间并报错：%v %v", loc, err)
	}
	if !strings.Contains(err.Error(), "数据库读不出来") {
		t.Fatalf("错误详情里应该带上原因：%v", err)
	}
}

func TestLoadLocationValid(t *testing.T) {
	loc, err := LoadLocation("Europe/Berlin")
	if err != nil || loc.String() != "Europe/Berlin" {
		t.Fatalf("合法时区读取失败：%v %v", loc, err)
	}
	loc, err = LoadLocation("")
	if err != nil || loc.String() != "Asia/Shanghai" {
		t.Fatalf("空时区应该是北京时间：%v %v", loc, err)
	}
}

func TestNextDaily(t *testing.T) {
	c := New(nil).WithNow(fixed())
	now := c.Now() // 北京时间 2026-12-16 09:20

	next, err := c.NextDaily(now, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC); !next.Equal(want) || next.Location() != time.UTC {
		t.Fatalf("今天 03:00 已过，应该是明天北京时间 03:00（UTC %v），实际 %v", want, next)
	}

	next, err = c.NextDaily(now, 10, 30)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 16, 2, 30, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("今天 10:30 还没到，应该是今天，实际 %v", next)
	}

	// 恰好等于当前时刻时算"已过"，排到明天，避免同一时刻执行两次。
	next, err = c.NextDaily(now, 9, 20)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 17, 1, 20, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("恰好等于当前时刻时应该排到明天，实际 %v", next)
	}
}

func TestNextDailyOtherZoneAndMonthEnd(t *testing.T) {
	c := New(zone("America/New_York"))
	after := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC) // 纽约 18:00
	next, err := c.NextDaily(after, 6, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2027, 1, 1, 11, 0, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("跨年计算不对：%v", next)
	}
}

func TestNextDailyInvalid(t *testing.T) {
	c := New(nil)
	for _, hm := range [][2]int{{-1, 0}, {24, 0}, {0, -1}, {0, 60}} {
		if _, err := c.NextDaily(time.Now(), hm[0], hm[1]); !errs.Is(err, errs.ClockInvalidSchedule) {
			t.Fatalf("%v 应该被拒绝：%v", hm, err)
		}
	}
}

func TestFormatAndParseUTC(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Date(2026, 12, 16, 9, 20, 0, 0, shanghai)
	s := FormatUTC(local)
	if s != "2026-12-16T01:20:00Z" {
		t.Fatalf("存储格式不对：%q", s)
	}
	back, err := ParseUTC(s)
	if err != nil || !back.Equal(local) || back.Location() != time.UTC {
		t.Fatalf("解析结果不对：%v %v", back, err)
	}
	back, err = ParseUTC("2026-12-16T09:20:00+08:00")
	if err != nil || back.Location() != time.UTC || back.Hour() != 1 {
		t.Fatalf("带时区的时间应该换成 UTC：%v %v", back, err)
	}
	if _, err := ParseUTC("2026/12/16"); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("格式不对应该报错：%v", err)
	}
}
