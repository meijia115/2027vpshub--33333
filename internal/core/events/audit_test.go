package events

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/meijia115/2027vpshub/internal/core/clock"
	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
	"github.com/meijia115/2027vpshub/internal/core/store"
)

// openTestDB 在临时目录里打开真的 SQLite 数据库，测试结束自动关闭。
func openTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), config.ForRoot(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func newTestAuditor(t *testing.T) (*Auditor, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	c := clock.New(nil).WithNow(func() time.Time { return fixedNow })
	return NewAuditor(db, c), db
}

func TestAuditWritesRow(t *testing.T) {
	a, _ := newTestAuditor(t)
	ctx := context.Background()
	if err := a.Audit(ctx, "admin", "auth.login", "panel", "ok", "::ffff:192.0.2.10", "第一次登录"); err != nil {
		t.Fatal(err)
	}
	if err := a.Audit(ctx, "vps", "settings.update", "", "ok", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Audit(ctx, "admin", "auth.login", "", "fail", " 2001:db8::1 ", ""); err != nil {
		t.Fatal(err)
	}
	list, err := a.List(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("应有 3 条，实际 %d", len(list))
	}
	first := list[2]
	if first.At != "2026-12-16T01:20:00Z" || first.Actor != "admin" || first.Action != "auth.login" ||
		first.Target != "panel" || first.Result != "ok" || first.IP != "192.0.2.10" || first.Detail != "第一次登录" {
		t.Fatalf("记录内容不对：%+v", first)
	}
	if list[1].IP != "" || list[0].IP != "2001:db8::1" {
		t.Fatalf("IP 规范化不对：%+v", list)
	}
}

func TestNewAuditorDefaultClock(t *testing.T) {
	a := NewAuditor(openTestDB(t), nil)
	if err := a.Audit(context.Background(), "admin", "auth.login", "", "ok", "", ""); err != nil {
		t.Fatal(err)
	}
	list, err := a.List(context.Background(), 1, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("应读到 1 条：%v %v", list, err)
	}
	if _, err := clock.ParseUTC(list[0].At); err != nil || !strings.HasSuffix(list[0].At, "Z") {
		t.Fatalf("时间应为 UTC：%q %v", list[0].At, err)
	}
}

func TestAuditRejectsBadInput(t *testing.T) {
	a, _ := newTestAuditor(t)
	ctx := context.Background()
	cases := [][6]string{
		{"", "auth.login", "", "ok", "", ""},
		{"admin", " ", "", "ok", "", ""},
		{"admin", "auth.login", "", "", "", ""},
		{"admin", "auth.login", "", "ok", "192.0.2.300", ""},
		{"admin", "auth.login", "", "ok", "192.0.2.1:22", ""},
	}
	for _, c := range cases {
		err := a.Audit(ctx, c[0], c[1], c[2], c[3], c[4], c[5])
		if !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("%v 应返回 core.invalid_argument：%v", c, err)
		}
	}
	list, err := a.List(ctx, 10, 0)
	if err != nil || len(list) != 0 {
		t.Fatalf("出错时不应写入：%v %v", list, err)
	}
}

func TestAuditRedactsAndTruncates(t *testing.T) {
	const fake = "FAKE_SECRET_audit_field_42"
	secret.RegisterRedact(fake)
	a, _ := newTestAuditor(t)
	ctx := context.Background()
	long := strings.Repeat("长", MaxFieldLen+100) + fake
	if err := a.Audit(ctx, "admin"+fake, "auth.login", fake, "ok", "", long); err != nil {
		t.Fatal(err)
	}
	list, err := a.List(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	e := list[0]
	if e.Actor != "admin"+secret.Mask || e.Target != secret.Mask {
		t.Fatalf("应打码：%+v", e)
	}
	if utf8.RuneCountInString(e.Detail) != MaxFieldLen || !strings.HasSuffix(e.Detail, truncatedMark) {
		t.Fatalf("detail 应截断到 %d 个字符并注明，实际 %d", MaxFieldLen, utf8.RuneCountInString(e.Detail))
	}
	if got := cleanField("短"); got != "短" {
		t.Fatalf("短字段不应改动：%q", got)
	}
}

func TestListPaging(t *testing.T) {
	a, _ := newTestAuditor(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if err := a.Audit(ctx, "admin", "auth.login", "", "ok", "198.51.100.7", ""); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := a.List(ctx, 2, 0)
	if err != nil || len(page1) != 2 || page1[0].ID <= page1[1].ID {
		t.Fatalf("第一页不对：%v %v", page1, err)
	}
	page2, err := a.List(ctx, 10, page1[1].ID)
	if err != nil || len(page2) != 3 || page2[0].ID >= page1[1].ID {
		t.Fatalf("第二页不对：%v %v", page2, err)
	}
}

func TestListRejectsBadLimit(t *testing.T) {
	a, _ := newTestAuditor(t)
	for _, n := range []int{0, -1, MaxListLimit + 1} {
		if _, err := a.List(context.Background(), n, 0); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("limit=%d 应返回 core.invalid_argument：%v", n, err)
		}
	}
}

func TestAuditDatabaseErrors(t *testing.T) {
	a, db := newTestAuditor(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.Audit(ctx, "admin", "auth.login", "", "ok", "", ""); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库出错应返回 store.query_failed：%v", err)
	}
	if _, err := a.List(ctx, 10, 0); !errs.Is(err, errs.StoreQueryFailed) {
		t.Fatalf("数据库出错应返回 store.query_failed：%v", err)
	}
}

func TestAuditorWithoutDB(t *testing.T) {
	a := NewAuditor(nil, nil)
	if err := a.Audit(context.Background(), "admin", "auth.login", "", "ok", "", ""); !errs.Is(err, errs.CoreInternal) {
		t.Fatalf("没有数据库应返回 core.internal：%v", err)
	}
	if _, err := a.List(context.Background(), 1, 0); !errs.Is(err, errs.CoreInternal) {
		t.Fatalf("没有数据库应返回 core.internal：%v", err)
	}
}
