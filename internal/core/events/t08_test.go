package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// TestT08NoSecretLeaks 是 T-08：同一个假秘密出现在进度消息、审计各字段、钩子返回的错误里，
// 订阅者收到的事件、core_audit 表里的全部行、日志输出都不能出现它的明文。
func TestT08NoSecretLeaks(t *testing.T) {
	const fake = "FAKE_SECRET_t08_events_9f3a"
	secret.RegisterRedact(fake)
	ctx := context.Background()
	logger, logs := newTestLogger(t)

	// 推送
	hub := NewHub(logger)
	ch, _ := subscribe(t, hub)
	hub.Progress("task-"+fake, "appstore", "正在登录 FTP，密码 "+fake)
	hub.Done("task-1", "appstore", errs.New(errs.FetchAllSourcesFailed, "下载失败："+fake, "重试 "+fake).WithDetail("token="+fake))
	hub.Done("task-2", "appstore", fmt.Errorf("raw error %s", fake))
	if err := hub.Publish(Event{Type: TypeGuardReverted, Reason: "自检失败 " + fake}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Publish(Event{Type: TypeAlert, Message: "提醒 " + fake}); err != nil {
		t.Fatal(err)
	}
	var events []string
	for i := 0; i < 5; i++ {
		b, err := json.Marshal(recv(t, ch))
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, string(b))
	}
	all := strings.Join(events, "\n")
	mustNotContain(t, all, fake)
	mustContain(t, all, secret.Mask)

	// 审计
	a, db := newTestAuditor(t)
	if err := a.Audit(ctx, "admin"+fake, "auth."+fake, "site "+fake, "fail "+fake, "203.0.113.5", "detail "+fake); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, "SELECT id, at, actor, action, target, result, ip, detail FROM core_audit")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })
	n := 0
	for rows.Next() {
		var id int64
		var f [7]string
		if err := rows.Scan(&id, &f[0], &f[1], &f[2], &f[3], &f[4], &f[5], &f[6]); err != nil {
			t.Fatal(err)
		}
		mustNotContain(t, strings.Join(f[:], "|"), fake)
		n++
	}
	if err := rows.Err(); err != nil || n != 1 {
		t.Fatalf("core_audit 应有 1 行：%d %v", n, err)
	}

	// 钩子
	hooks := NewHooks(logger)
	_ = hooks.On(HookCertRenewed, "edge", func(ctx context.Context, data map[string]string) error {
		return fmt.Errorf("reload with key %s failed", fake)
	})
	_ = hooks.On(HookCertRenewed, "notify", func(ctx context.Context, data map[string]string) error {
		panic("panic with " + fake)
	})
	_ = hooks.On(HookSiteBeforeDelete, "proxy"+fake, func(ctx context.Context, data map[string]string) error {
		return errs.New(errs.CoreConflict, "被占用 "+fake, "处理 "+fake).WithDetail(fake)
	})
	if err := hooks.Emit(ctx, HookCertRenewed, nil); err != nil {
		t.Fatal(err)
	}
	err = hooks.Emit(ctx, HookSiteBeforeDelete, nil)
	if !errs.Is(err, errs.EventsHookRejected) {
		t.Fatalf("应返回 events.hook_rejected：%v", err)
	}
	mustNotContain(t, err.Error(), fake)
	b, _ := json.Marshal(errs.ToPublic(err))
	mustNotContain(t, string(b), fake)

	// 日志：上面三部分写的全部日志
	out := logs.String()
	mustContain(t, out, "事件钩子处理失败")
	mustNotContain(t, out, fake)
}
