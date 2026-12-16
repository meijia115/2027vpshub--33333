package errs_test

import (
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// TestSecretRedactsErrsOutput 是 T-08 在 errs 这一处的检查：用 secret 登记的假秘密，
// 无论写在出了什么事、技术细节还是被包装的底层错误里，日志文字和网页错误里都看不到它。
func TestSecretRedactsErrsOutput(t *testing.T) {
	fake := "FAKE_SECRET_errs_t08_" + "value"
	secret.RegisterRedact(fake)
	inner := errs.New(errs.CoreInternal, "", "").WithDetail("内层 " + fake)
	e := errs.Wrap(inner, errs.StoreQueryFailed, "保存 "+fake+" 失败", "").WithDetail("dsn=" + fake)
	text := e.Error()
	if strings.Contains(text, fake) {
		t.Fatalf("日志文字里出现了假秘密：%s", text)
	}
	if !strings.Contains(text, secret.Mask) {
		t.Fatalf("日志文字没有打码：%s", text)
	}
	p := errs.ToPublic(e)
	if strings.Contains(p.What, fake) || strings.Contains(p.Fix, fake) {
		t.Fatalf("网页错误里出现了假秘密：%+v", p)
	}
}
