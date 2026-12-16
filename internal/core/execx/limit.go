package execx

import "bytes"

// limitedBuffer 只保留前 limit 个字节，后面的丢掉并记下"截断过"。
// 它总是告诉子进程"全部写进去了"，这样子进程不会因为写不进去而卡住或报错。
type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

// Write 写入输出；超出上限的部分丢弃。
func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := b.limit - b.buf.Len()
	switch {
	case room >= len(p):
		b.buf.Write(p)
	case room > 0:
		b.buf.Write(p[:room])
		b.truncated = true
	case len(p) > 0:
		b.truncated = true
	}
	return len(p), nil
}
