package guard

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// errTooSlow 表示回调超过时间上限还没返回。
var errTooSlow = errors.New("callback did not finish within the time limit")

// errNoPersist 表示需要保存到硬盘，却没有可用的保存函数。
var errNoPersist = errors.New("kind has no persist function")

// panicError 是回调 panic 后转成的错误。panic 的内容先打码，因为它可能带着快照里的秘密。
type panicError struct {
	msg string
}

func (p *panicError) Error() string {
	return "panic: " + p.msg
}

// safeCall 执行一个回调，把 panic 转成错误：模块的回调写错了也不能让面板崩掉、更不能让恢复流程中断。
func safeCall(ctx context.Context, f func(ctx context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &panicError{msg: secret.Redact(fmt.Sprint(r))}
		}
	}()
	return f(ctx)
}

// callLimited 在自己的协程里执行回调（panic 被兜住），最多等 limit，超时返回 errTooSlow。
// 回调拿到的 ctx 跟随调用方取消、到 limit 也会取消，好让写得规矩的回调尽快收手；
// 但 guard 等不等只看时间、不看调用方取消：调用方取消后回调多半很快返回，等它真正返回再去恢复，
// 才不会出现“恢复做完了、回调才把改动又写回去”。超时后回调可能仍在后台跑，返回的 exited 在它真正返回时关闭。
func callLimited(ctx context.Context, limit time.Duration, f func(ctx context.Context) error) (<-chan struct{}, error) {
	wait, stopWait := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer stopWait()
	cctx, cancel := context.WithTimeout(ctx, limit)
	exited := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		defer close(exited)
		defer cancel()
		done <- safeCall(cctx, f)
	}()
	select {
	case err := <-done:
		return exited, err
	case <-wait.Done():
		return exited, errTooSlow
	}
}

// runPersist 执行保存到硬盘的回调：不跟随调用方的取消（你已经点了确认，网页断开也要存好），最多等 persistLimit。
func (g *Guard) runPersist(ctx context.Context, persist func(ctx context.Context) error) (<-chan struct{}, error) {
	if persist == nil {
		return nil, errNoPersist
	}
	return callLimited(context.WithoutCancel(ctx), g.persistLimit, persist)
}

// redactErr 返回打码后的错误文字，给日志用。回调的原始错误只能经它进日志，不能进返回值、数据库和事件。
func redactErr(err error) string {
	if err == nil {
		return ""
	}
	return secret.Redact(err.Error())
}
