package events

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// lockedBuffer 是加了锁的内存缓冲：钩子在别的协程里写日志，测试同时读，不加锁过不了 -race。
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newTestLogger 返回写到内存的日志器（Debug 级别也记），用来检查日志内容。
func newTestLogger(t *testing.T) (*slog.Logger, *lockedBuffer) {
	t.Helper()
	b := &lockedBuffer{}
	return slog.New(slog.NewTextHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug})), b
}

// mustContain 检查文字里有指定内容。
func mustContain(t *testing.T, s, want string) {
	t.Helper()
	if !strings.Contains(s, want) {
		t.Fatalf("应该包含 %q，实际：%s", want, s)
	}
}

// mustNotContain 检查文字里没有指定内容。
func mustNotContain(t *testing.T, s, bad string) {
	t.Helper()
	if strings.Contains(s, bad) {
		t.Fatalf("不应该包含 %q，实际：%s", bad, s)
	}
}
