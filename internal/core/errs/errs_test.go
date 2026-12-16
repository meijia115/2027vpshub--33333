package errs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
)

func TestNewUsesTableDefaults(t *testing.T) {
	e := New(CoreNotFound, "", "")
	if e.Code != CoreNotFound || e.What == "" || e.Fix == "" {
		t.Fatalf("默认说明没有填上：%+v", e)
	}
	custom := New(CoreNotFound, "找不到这个任务", "请刷新页面")
	if custom.What != "找不到这个任务" || custom.Fix != "请刷新页面" {
		t.Fatalf("自定义说明被覆盖了：%+v", custom)
	}
}

func TestNewUnknownValidCode(t *testing.T) {
	e := New("demo.something_wrong", "", "")
	if e.Code != "demo.something_wrong" {
		t.Fatalf("合法但不在表里的编号被改了：%s", e.Code)
	}
	if e.What == "" || e.Fix != "请把日志发给我" {
		t.Fatalf("没有兜底说明：%+v", e)
	}
}

func TestNewInvalidCode(t *testing.T) {
	for _, bad := range []string{"", "core", "Core.bad", "core.Bad", "core-x.y", ".x", "core."} {
		e := New(bad, "", "")
		if e.Code != CoreInternal {
			t.Fatalf("编号 %q 格式不对却没有改成 core.internal：%s", bad, e.Code)
		}
		if !strings.Contains(e.Detail, "错误编号格式不对") {
			t.Fatalf("Detail 没有记下原因：%q", e.Detail)
		}
	}
}

func TestValidCode(t *testing.T) {
	good := []string{"core.not_found", "fetch.checksum_mismatch", "a.b", "m1.x_2"}
	for _, c := range good {
		if !ValidCode(c) {
			t.Fatalf("%q 应该是合法编号", c)
		}
	}
	bad := []string{"", "x", "1a.b", "a.b.c", "a.B", "a b.c"}
	for _, c := range bad {
		if ValidCode(c) {
			t.Fatalf("%q 不应该是合法编号", c)
		}
	}
}

func TestTableCodesAreValid(t *testing.T) {
	codes := Codes()
	if len(codes) == 0 {
		t.Fatal("编号表是空的")
	}
	for i, c := range codes {
		if !ValidCode(c) {
			t.Fatalf("编号表里的 %q 格式不对", c)
		}
		if i > 0 && codes[i-1] >= c {
			t.Fatal("Codes 没有按顺序返回")
		}
		e, ok := Lookup(c)
		if !ok || e.Code != c || e.What == "" || e.Fix == "" {
			t.Fatalf("编号 %q 的说明不完整：%+v", c, e)
		}
	}
	for _, must := range []string{FetchAllSourcesFailed, FetchChecksumMismatch, FirewallLockoutBlocked, EdgeSelfcheckFailed} {
		if _, ok := Lookup(must); !ok {
			t.Fatalf("02 号第二节示例编号 %s 不在表里", must)
		}
	}
	if _, ok := Lookup("demo.nothing"); ok {
		t.Fatal("不存在的编号不应该查得到")
	}
}

func TestErrorText(t *testing.T) {
	e := New(CoreConflict, "任务正在运行", "")
	if got := e.Error(); got != "core.conflict：任务正在运行" {
		t.Fatalf("Error() 文字不对：%q", got)
	}
	d := e.WithDetail("task 12")
	if got := d.Error(); got != "core.conflict：任务正在运行（详情：task 12）" {
		t.Fatalf("带 Detail 的 Error() 文字不对：%q", got)
	}
	if e.Detail != "" {
		t.Fatal("WithDetail 改动了原来的错误")
	}
	dd := d.WithDetail("again")
	if dd.Detail != "task 12；again" {
		t.Fatalf("Detail 追加不对：%q", dd.Detail)
	}
	if same := d.WithDetail(""); same.Detail != "task 12" {
		t.Fatalf("空 Detail 不应该改动原有内容：%q", same.Detail)
	}
}

func TestWrapAndUnwrap(t *testing.T) {
	base := fs.ErrNotExist
	e := Wrap(base, CoreNotFound, "", "")
	if !errors.Is(e, fs.ErrNotExist) {
		t.Fatal("errors.Is 看不到被包装的底层错误")
	}
	if e.Unwrap() != base {
		t.Fatal("Unwrap 返回的不是底层错误")
	}
	if !strings.Contains(e.Detail, base.Error()) {
		t.Fatalf("Detail 没有记下底层错误：%q", e.Detail)
	}
	noErr := New(CoreNotFound, "", "").WithErr(nil)
	if noErr.Err != nil || noErr.Detail != "" {
		t.Fatalf("WithErr(nil) 不应该改动内容：%+v", noErr)
	}
}

func TestIsAndAs(t *testing.T) {
	inner := New(ExecxTimeout, "", "")
	outer := fmt.Errorf("外层：%w", inner)
	if !errors.Is(outer, New(ExecxTimeout, "", "")) {
		t.Fatal("errors.Is 不能按编号识别")
	}
	if errors.Is(outer, New(ExecxFailed, "", "")) {
		t.Fatal("不同编号不应该被认为相同")
	}
	if errors.Is(outer, &Error{}) {
		t.Fatal("空编号不应该匹配任何错误")
	}
	if !Is(outer, ExecxTimeout) || Is(outer, ExecxFailed) || Is(nil, ExecxTimeout) {
		t.Fatal("Is 辅助函数判断不对")
	}
	var got *Error
	if !errors.As(outer, &got) || got.Code != ExecxTimeout {
		t.Fatal("errors.As 取不出统一错误")
	}
	if CodeOf(outer) != ExecxTimeout || CodeOf(errors.New("plain")) != "" {
		t.Fatal("CodeOf 结果不对")
	}
	if e := inner; e.Is(errors.New("plain")) {
		t.Fatal("普通错误不应该匹配")
	}
}

func TestToPublicNeverHasDetail(t *testing.T) {
	e := New(StoreQueryFailed, "", "").WithDetail("SQL 原文：select * from core_settings")
	p := ToPublic(fmt.Errorf("包了一层：%w", e))
	if p.Code != StoreQueryFailed || p.What == "" || p.Fix == "" {
		t.Fatalf("ToPublic 结果不对：%+v", p)
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, "select") || strings.Contains(strings.ToLower(s), "detail") {
		t.Fatalf("给网页的错误里出现了技术细节：%s", s)
	}
	if !strings.Contains(s, `"code"`) || !strings.Contains(s, `"what"`) || !strings.Contains(s, `"fix"`) {
		t.Fatalf("JSON 字段名不对：%s", s)
	}
}

func TestToPublicPlainError(t *testing.T) {
	p := ToPublic(errors.New("open /etc/x: permission denied"))
	if p.Code != CoreInternal {
		t.Fatalf("普通错误应该显示成 core.internal：%+v", p)
	}
	if strings.Contains(p.What, "permission") || strings.Contains(p.Fix, "permission") {
		t.Fatalf("英文原文漏到了网页错误里：%+v", p)
	}
	if ToPublic(nil).Code != CoreInternal {
		t.Fatal("nil 错误也应该给出兜底说明")
	}
}

func TestRedactorAppliedEverywhere(t *testing.T) {
	const fake = "FAKE_SECRET_errs_value_01"
	prev := SetRedactor(func(s string) string { return strings.ReplaceAll(s, fake, "******") })
	t.Cleanup(func() { SetRedactor(prev) })

	e := New(CoreInternal, "出错了："+fake, "请检查 "+fake).WithDetail("token=" + fake)
	if strings.Contains(e.Error(), fake) {
		t.Fatalf("Error() 里出现了秘密：%s", e.Error())
	}
	if !strings.Contains(e.Error(), "******") {
		t.Fatalf("Error() 没有打码：%s", e.Error())
	}
	p := ToPublic(e)
	if strings.Contains(p.What, fake) || strings.Contains(p.Fix, fake) {
		t.Fatalf("网页错误里出现了秘密：%+v", p)
	}
}

func TestRedactWithoutRedactor(t *testing.T) {
	prev := SetRedactor(nil)
	t.Cleanup(func() { SetRedactor(prev) })
	if got := redact("abc"); got != "abc" {
		t.Fatalf("没有登记打码函数时应该原样返回：%q", got)
	}
	if got := redact(""); got != "" {
		t.Fatalf("空文字应该原样返回：%q", got)
	}
}
