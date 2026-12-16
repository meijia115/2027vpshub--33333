package svc

import (
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// pathPattern 是服务文件里允许出现的路径写法：只用常见安全字符，不含空格、引号、反斜杠、%、$，
// 这样路径原样写进服务文件也不会被 systemd 当成占位符、变量或续行。
var pathPattern = regexp.MustCompile(`^/[A-Za-z0-9_./@+-]*$`)

// accountPattern 是运行用户、组名允许的写法（和 useradd 的常见规则一致）。
var accountPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,31}$`)

// depPattern 是 After、Wants 里依赖的单元名写法：和服务名一样，但可以是 .target 等其他类型，所以不补后缀。
var depPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,254}$`)

// invalidUnit 生成 svc.invalid_unit 错误，Detail 写明是哪个字段、为什么不对。
func invalidUnit(field, why string) error {
	return errs.New(errs.SvcInvalidUnit, "", "").WithDetail("字段 " + field + "：" + why)
}

// hasControl 判断文字里有没有换行、回车等控制字符：有的话可以在服务文件里注入额外的配置行。
func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return true
		}
	}
	return false
}

// checkText 检查一个通用文字字段：不能有控制字符、反斜杠（行尾的反斜杠会被 systemd 当成续行），首尾不能有空白。
func checkText(field, s string) error {
	switch {
	case hasControl(s):
		return invalidUnit(field, "不能包含换行、回车等控制字符")
	case strings.Contains(s, `\`):
		return invalidUnit(field, "不能包含反斜杠")
	case strings.TrimSpace(s) != s:
		return invalidUnit(field, "开头和结尾不能有空白")
	}
	return nil
}

// checkPath 检查一个绝对路径字段：必须是干净的绝对路径，且只含安全字符。
// 用 path 而不是 filepath：服务文件里永远是 Linux 路径，在 Windows 上跑测试也要按 Linux 规则判断。
func checkPath(field, p string) error {
	if hasControl(p) {
		return invalidUnit(field, "不能包含换行、回车等控制字符")
	}
	if !pathPattern.MatchString(p) || path.Clean(p) != p {
		return invalidUnit(field, "必须是干净的绝对路径，只能包含字母、数字和 _ . / @ + -")
	}
	return nil
}

// escapeSpecifier 把 % 写成 %%：systemd 会把 %n、%i 这类写法换成服务名等内容。
func escapeSpecifier(s string) string {
	return strings.ReplaceAll(s, "%", "%%")
}

// quoteArg 按 systemd 的规则给 ExecStart 的一个参数加双引号：
// \ 写成 \\，" 写成 \"（引号里的转义），$ 写成 $$（防止被当成环境变量展开），% 写成 %%（防止被当成占位符）。
// 每个参数都加引号，参数里有空格、单引号、分号也只是普通字符。
func quoteArg(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '$':
			b.WriteString("$$")
		case '%':
			b.WriteString("%%")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
