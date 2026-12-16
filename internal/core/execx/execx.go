package execx

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// DefaultTimeout 是系统命令的默认超时（需求 F1-05）；调用方只能缩短，不能延长。
const DefaultTimeout = 60 * time.Second

// DefaultMaxOutput 是标准输出、错误输出各自保留的上限：1 MB，超出部分截断，防止 1GB 小机器被撑爆。
const DefaultMaxOutput = 1 << 20

// waitDelay 是超时或取消后，等子进程退出、输出管道关闭的最长时间；过了就强制收尾，保证 Run 一定会返回。
const waitDelay = 3 * time.Second

// truncatedNote 是输出被截断时追加的说明。
const truncatedNote = "\n……（输出超过上限，后面的内容已截断）"

// cleanPath 是默认给子进程的 PATH，不继承面板自己的环境变量。
const cleanPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Result 是一次命令执行的结果。输出里已登记的秘密都已打码。
type Result struct {
	Stdout          string // 标准输出
	Stderr          string // 错误输出
	ExitCode        int    // 退出码；没能启动或被强制结束时是 -1
	StdoutTruncated bool   // 标准输出超过上限被截断
	StderrTruncated bool   // 错误输出超过上限被截断
}

// Runner 是"执行系统命令"的接口。真实实现是 Executor，测试用 Fake。
// 其他包（例如 safefile）只依赖这个接口，测试时换成 Fake，就不会真的执行系统命令。
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (Result, error)
}

// Options 是执行系统命令的设置。零值就是默认设置。
type Options struct {
	Timeout   time.Duration     // 超时；为 0 或超过 60 秒时按 60 秒
	Env       []string          // 额外的环境变量，格式 KEY=VALUE；默认只有干净的 PATH 和 LANG=C.UTF-8
	Dir       string            // 工作目录；为空时用面板自己的工作目录
	MaxOutput int               // 每种输出保留的字节数上限；为 0 或超过 1 MB 时按 1 MB
	Programs  map[string]string // 程序短名登记表；为 nil 时用 config.Programs()
}

// Executor 是真正执行系统命令的 Runner。
type Executor struct {
	opts Options
}

// New 按设置创建一个执行器。
func New(opts Options) *Executor {
	return &Executor{opts: opts}
}

// Run 用默认设置执行一条命令：程序名 + 参数列表（需求 F1-05、宪法第 26 条）。
func Run(ctx context.Context, name string, args ...string) (Result, error) {
	return New(Options{}).Run(ctx, name, args...)
}

// Run 执行一条命令。程序名必须是绝对路径或登记表里的短名，否则返回 execx.not_allowed；
// 参数原样交给程序，不经过 shell，所以参数里的任何字符都不会被当成命令执行。
// 退出码不是 0 时返回 execx.failed，超时返回 execx.timeout，被取消返回 execx.canceled；
// 出错时 Result 里仍然带着已经拿到的输出。
func (e *Executor) Run(ctx context.Context, name string, args ...string) (Result, error) {
	path, err := e.resolve(name)
	if err != nil {
		return Result{ExitCode: -1}, err
	}
	env, err := e.env()
	if err != nil {
		return Result{ExitCode: -1}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, e.timeout())
	defer cancel()

	cmd := exec.CommandContext(runCtx, path, args...)
	cmd.Env = env
	cmd.Dir = e.opts.Dir
	cmd.WaitDelay = waitDelay
	setProcessGroup(cmd)
	stdout := &limitedBuffer{limit: e.maxOutput()}
	stderr := &limitedBuffer{limit: e.maxOutput()}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	runErr := cmd.Run()
	res := Result{
		Stdout:          finish(stdout),
		Stderr:          finish(stderr),
		ExitCode:        -1,
		StdoutTruncated: stdout.truncated,
		StderrTruncated: stderr.truncated,
	}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}
	if runErr == nil {
		return res, nil
	}
	detail := "命令：" + describe(name, args) + "；退出码：" + strconv.Itoa(res.ExitCode)
	if tail := lastLines(res.Stderr, 5); tail != "" {
		detail += "；错误输出：" + tail
	}
	switch ctxErr := runCtx.Err(); {
	case errors.Is(ctxErr, context.DeadlineExceeded):
		return res, errs.New(errs.ExecxTimeout, "", "").WithDetail(detail)
	case ctxErr != nil:
		return res, errs.New(errs.ExecxCanceled, "", "").WithDetail(detail)
	default:
		return res, errs.Wrap(runErr, errs.ExecxFailed, "", "").WithDetail(detail)
	}
}

// resolve 把程序名换成绝对路径：本身是干净的绝对路径就直接用；不带路径的短名到登记表里查；其余一律拒绝。
func (e *Executor) resolve(name string) (string, error) {
	notAllowed := func(why string) (string, error) {
		return "", errs.New(errs.ExecxNotAllowed, "", "").WithDetail(why + "：" + secret.Redact(name))
	}
	switch {
	case name == "":
		return notAllowed("程序名为空")
	case filepath.IsAbs(name):
		if filepath.Clean(name) != name {
			return notAllowed("绝对路径里不能有 . 或 .. 这类写法")
		}
		return name, nil
	case strings.ContainsAny(name, `/\`):
		return notAllowed("程序名只能是绝对路径或登记过的短名，不能是相对路径")
	}
	programs := e.opts.Programs
	if programs == nil {
		programs = config.Programs()
	}
	p, ok := programs[name]
	if !ok || !filepath.IsAbs(p) {
		return notAllowed("程序不在允许执行的登记表里")
	}
	return p, nil
}

// env 生成子进程的环境变量：干净的 PATH、LANG=C.UTF-8，再加上调用方指定的；不继承面板自己的环境变量。
func (e *Executor) env() ([]string, error) {
	env := []string{"PATH=" + cleanPath, "LANG=C.UTF-8"}
	// Windows 上没有 SystemRoot 很多程序启动不了；这只影响在 Windows 上跑测试，目标机器 Linux 不受影响。
	if v := os.Getenv("SystemRoot"); runtime.GOOS == "windows" && v != "" {
		env = append(env, "SystemRoot="+v)
	}
	for _, kv := range e.opts.Env {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" || strings.ContainsAny(k, " \t\n") {
			return nil, errs.New(errs.CoreInvalidArgument, "环境变量格式不对，应为 KEY=VALUE", "").WithDetail("变量名：" + secret.Redact(k))
		}
		env = append(env, kv)
	}
	return env, nil
}

// timeout 返回实际超时：只能比默认的 60 秒短。
func (e *Executor) timeout() time.Duration {
	if e.opts.Timeout <= 0 || e.opts.Timeout > DefaultTimeout {
		return DefaultTimeout
	}
	return e.opts.Timeout
}

// maxOutput 返回实际的输出上限：只能比默认的 1 MB 小。
func (e *Executor) maxOutput() int {
	if e.opts.MaxOutput <= 0 || e.opts.MaxOutput > DefaultMaxOutput {
		return DefaultMaxOutput
	}
	return e.opts.MaxOutput
}

// finish 取出输出、打码，截断过的加上说明。
func finish(b *limitedBuffer) string {
	s := secret.Redact(b.buf.String())
	if b.truncated {
		s += truncatedNote
	}
	return s
}

// describe 把命令写成给日志看的一行文字，已登记的秘密打码。
// 每个参数先打码再加引号：加引号会转义一些字符，先加引号的话秘密就对不上、打不了码。
func describe(name string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, secret.Redact(name))
	for _, a := range args {
		parts = append(parts, strconv.Quote(secret.Redact(a)))
	}
	return strings.Join(parts, " ")
}

// lastLines 取文字的最后 n 行，写进错误详情，帮助排查又不会把大段输出塞进日志。
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
