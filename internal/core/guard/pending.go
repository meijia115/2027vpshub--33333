package guard

import (
	"log/slog"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// maskedToken 返回令牌的显示形式：有令牌就显示 ******，没有就空着。
// 令牌原文只能交给调用方本人；谁顺手把 Pending 打印进日志或错误里，也只会看到 ******。
func (p Pending) maskedToken() string {
	if p.Token == "" {
		return ""
	}
	return secret.Mask
}

// String 让 fmt.Print、%v、%+v 打印 Pending 时令牌显示为 ******。
func (p Pending) String() string {
	return "guard.Pending{Kind:" + p.Kind + " Token:" + p.maskedToken() + " Deadline:" + clock.FormatUTC(p.Deadline) + "}"
}

// LogValue 让 slog 记录 Pending 时令牌显示为 ******。
func (p Pending) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("kind", p.Kind),
		slog.String("token", p.maskedToken()),
		slog.String("deadline", clock.FormatUTC(p.Deadline)),
	)
}
