package errs

import (
	"errors"
	"regexp"
	"sync"
)

// Error 是全项目统一的错误格式（02 号第二节）。
// 字段只能加不能删：Code、What、Fix、Detail 是接口约定，Err 是本包为了支持 errors.Is / errors.As 额外加的。
type Error struct {
	Code   string // 错误编号，格式：模块名.原因，例如 "fetch.checksum_mismatch"
	What   string // 出了什么事（中文，一句话）
	Fix    string // 你该怎么做（中文，一句话；没有办法时写"请把日志发给我"）
	Detail string // 技术细节，只写进日志，不在网页上显示；输出前一律经过秘密打码
	Err    error  // 被包装的底层错误，可以为空
}

// Public 是给网页看的错误，只有编号、出了什么事、你该怎么做三项，永远不带 Detail（02 号第三节）。
type Public struct {
	Code string `json:"code"`
	What string `json:"what"`
	Fix  string `json:"fix"`
}

// codePattern 是错误编号的格式：小写英文开头的模块名 + 点 + 原因，只允许小写英文、数字、下划线。
var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z0-9_]+$`)

// redactMu 保护 redactFn。打码函数由 secret 包在启动时登记，避免 errs 反过来导入 secret 形成循环。
var (
	redactMu sync.RWMutex
	redactFn func(string) string
)

// SetRedactor 登记打码函数，返回之前登记的函数。
// secret 包在 init 里调用它，所以只要程序里用了 secret 登记过秘密，errs 输出的文字就一定会打码。
func SetRedactor(f func(string) string) func(string) string {
	redactMu.Lock()
	defer redactMu.Unlock()
	prev := redactFn
	redactFn = f
	return prev
}

// redact 用已登记的打码函数处理文字；还没有登记时原样返回（此时也不可能有已登记的秘密）。
func redact(s string) string {
	redactMu.RLock()
	f := redactFn
	redactMu.RUnlock()
	if f == nil || s == "" {
		return s
	}
	return f(s)
}

// ValidCode 判断错误编号是否符合"模块名.原因"格式。
func ValidCode(code string) bool {
	return codePattern.MatchString(code)
}

// New 生成一个统一错误。what、fix 为空时使用编号表里的默认说明。
// 编号格式不对属于程序写错了，为了不让程序崩溃，改用 core.internal 并把原编号记进 Detail。
func New(code, what, fix string) *Error {
	e := &Error{Code: code, What: what, Fix: fix}
	if !ValidCode(code) {
		e.Detail = "错误编号格式不对：" + code
		e.Code = CoreInternal
	}
	if d, ok := Lookup(e.Code); ok {
		if e.What == "" {
			e.What = d.What
		}
		if e.Fix == "" {
			e.Fix = d.Fix
		}
	}
	if e.What == "" {
		e.What = "出现了一个没有说明的错误"
	}
	if e.Fix == "" {
		e.Fix = "请把日志发给我"
	}
	return e
}

// Wrap 生成一个包装了底层错误的统一错误；Detail 自动记下底层错误的文字（输出时会打码）。
func Wrap(err error, code, what, fix string) *Error {
	e := New(code, what, fix)
	return e.WithErr(err)
}

// WithDetail 返回一个带上技术细节的副本，原错误不变（同一个错误值可能被多处共用）。
func (e *Error) WithDetail(detail string) *Error {
	c := *e
	if c.Detail != "" && detail != "" {
		c.Detail = c.Detail + "；" + detail
	} else if detail != "" {
		c.Detail = detail
	}
	return &c
}

// WithErr 返回一个包装了底层错误的副本，并把底层错误的文字追加进 Detail。
func (e *Error) WithErr(err error) *Error {
	if err == nil {
		c := *e
		return &c
	}
	c := e.WithDetail(err.Error())
	c.Err = err
	return c
}

// Error 返回给日志看的文字：编号 + 出了什么事 + 打码后的技术细节。
func (e *Error) Error() string {
	s := e.Code + "：" + redact(e.What)
	if e.Detail != "" {
		s += "（详情：" + redact(e.Detail) + "）"
	}
	return s
}

// Unwrap 让 errors.Is / errors.As 能看到被包装的底层错误。
func (e *Error) Unwrap() error {
	return e.Err
}

// Is 让 errors.Is(err, errs.New(编号, "", "")) 按编号判断是不是同一类错误。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code != "" && t.Code == e.Code
}

// ToPublic 把任意错误转换成给网页看的格式。不是统一错误的，一律显示成 core.internal，
// 以免把英文原文或技术细节露给网页（02 号第三节"永远不返回 Detail 字段和任何秘密"）。
func ToPublic(err error) Public {
	var e *Error
	if !errors.As(err, &e) || e == nil {
		e = New(CoreInternal, "", "")
	}
	return Public{Code: e.Code, What: redact(e.What), Fix: redact(e.Fix)}
}

// CodeOf 返回错误的编号；不是统一错误时返回空字符串。
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) && e != nil {
		return e.Code
	}
	return ""
}

// Is 判断错误链里有没有指定编号的统一错误。
func Is(err error, code string) bool {
	return err != nil && errors.Is(err, &Error{Code: code})
}
