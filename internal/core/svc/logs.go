package svc

import (
	"context"
	"strconv"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// DefaultLogLines 是没有指定行数时读取的日志行数。
const DefaultLogLines = 100

// MaxLogLines 是一次最多读取的日志行数：再多网页也看不过来，还会占内存。
const MaxLogLines = 500

// Logs 读取服务最近 lines 行日志，按时间从旧到新。lines 为 0 时读 100 行；小于 1 按 1、大于 500 按 500。
// 输出里已登记的秘密已由 execx 打码。没有日志时返回空列表，不算错误。
func (m *Manager) Logs(ctx context.Context, name string, lines int) ([]string, error) {
	unit, err := unitName(name)
	if err != nil {
		return nil, err
	}
	n := clampLines(lines)
	res, err := m.Runner.Run(ctx, journalctl,
		"--unit="+unit,
		"--lines="+strconv.Itoa(n),
		"--no-pager",
		"--output=short-iso",
		"--quiet",
	)
	if err != nil {
		return nil, errs.Wrap(err, errs.SvcActionFailed, "读取服务 "+unit+" 的日志失败", "请把日志发给我")
	}
	out := []string{}
	for _, line := range strings.Split(strings.TrimRight(res.Stdout, "\r\n"), "\n") {
		line = strings.TrimRight(line, "\r")
		if line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}

// clampLines 把行数限制在 1～500 之间，0 表示用默认值。
func clampLines(n int) int {
	switch {
	case n == 0:
		return DefaultLogLines
	case n < 1:
		return 1
	case n > MaxLogLines:
		return MaxLogLines
	}
	return n
}
