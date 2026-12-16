package execx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/secret"
)

// 编译时确认两个实现都满足 Runner 接口。
var (
	_ Runner = (*Executor)(nil)
	_ Runner = (*Fake)(nil)
)

// helperEnv 是让测试程序"扮演子进程"的开关。execx 默认不继承环境变量，所以要通过 Options.Env 传进去。
const helperEnv = "VPSHUB_EXECX_HELPER=1"

// TestHelperProcess 不是真正的测试：它是被 execx 当成子进程启动的"测试程序自己"，
// 按参数做出各种行为（输出、报错、睡眠）。这是 Go 常用的写法，不会调用任何真实系统程序。
func TestHelperProcess(t *testing.T) {
	if os.Getenv("VPSHUB_EXECX_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if len(args) == 0 {
		os.Exit(90)
	}
	switch args[0] {
	case "echo":
		fmt.Fprint(os.Stdout, strings.Join(args[1:], "|"))
		os.Exit(0)
	case "fail":
		fmt.Fprint(os.Stdout, "部分输出")
		fmt.Fprint(os.Stderr, "出错了："+strings.Join(args[2:], " "))
		code, _ := strconv.Atoi(args[1])
		os.Exit(code)
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "big":
		fmt.Fprint(os.Stdout, strings.Repeat("a", 5000))
		fmt.Fprint(os.Stderr, strings.Repeat("b", 5000))
		os.Exit(0)
	case "env":
		fmt.Fprintf(os.Stdout, "PATH=%s;LANG=%s;HOME=%s;EXTRA=%s", os.Getenv("PATH"), os.Getenv("LANG"), os.Getenv("HOME"), os.Getenv("VPSHUB_EXTRA"))
		os.Exit(0)
	case "pwd":
		wd, _ := os.Getwd()
		fmt.Fprint(os.Stdout, wd)
		os.Exit(0)
	}
	os.Exit(91)
}

// helper 返回启动"测试程序自己"所需的程序路径和参数前缀。
func helper(t *testing.T, mode ...string) (string, []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe, append([]string{"-test.run=^TestHelperProcess$", "--"}, mode...)
}

func newHelperExecutor(opts Options) *Executor {
	opts.Env = append(opts.Env, helperEnv)
	return New(opts)
}

func TestRunEcho(t *testing.T) {
	exe, args := helper(t, "echo", "a b", "c;d", "$(x)", "'q'")
	res, err := newHelperExecutor(Options{}).Run(context.Background(), exe, args...)
	if err != nil {
		t.Fatal(err)
	}
	// 参数原样传给程序，空格、分号、$() 都不会被当成命令解释。
	if res.Stdout != "a b|c;d|$(x)|'q'" || res.ExitCode != 0 {
		t.Fatalf("输出不对：%+v", res)
	}
}

func TestRunNonZeroExit(t *testing.T) {
	exe, args := helper(t, "fail", "3", "磁盘满了")
	res, err := newHelperExecutor(Options{}).Run(context.Background(), exe, args...)
	if !errs.Is(err, errs.ExecxFailed) {
		t.Fatalf("退出码不是 0 时应该返回 execx.failed：%v", err)
	}
	if res.ExitCode != 3 || res.Stdout != "部分输出" || !strings.Contains(res.Stderr, "磁盘满了") {
		t.Fatalf("出错时也要带回输出和退出码：%+v", res)
	}
	if !strings.Contains(err.Error(), "退出码：3") || !strings.Contains(err.Error(), "磁盘满了") {
		t.Fatalf("错误详情里应该有退出码和错误输出：%v", err)
	}
}

func TestRunRedactsSecrets(t *testing.T) {
	fake := "FAKE_SECRET_execx_output_" + "01"
	secret.RegisterRedact(fake)
	exe, args := helper(t, "fail", "2", "token="+fake)
	res, err := newHelperExecutor(Options{}).Run(context.Background(), exe, args...)
	if err == nil {
		t.Fatal("应该返回错误")
	}
	for name, s := range map[string]string{"错误输出": res.Stderr, "错误文字": err.Error()} {
		if strings.Contains(s, fake) {
			t.Fatalf("%s里出现了假秘密：%s", name, s)
		}
		if !strings.Contains(s, secret.Mask) {
			t.Fatalf("%s没有打码：%s", name, s)
		}
	}
	exe, args = helper(t, "echo", fake)
	res, err = newHelperExecutor(Options{}).Run(context.Background(), exe, args...)
	if err != nil || strings.Contains(res.Stdout, fake) || res.Stdout != secret.Mask {
		t.Fatalf("标准输出没有打码：%+v %v", res, err)
	}
}

func TestRunTimeoutKillsProcess(t *testing.T) {
	exe, args := helper(t, "sleep")
	start := time.Now()
	res, err := newHelperExecutor(Options{Timeout: 300 * time.Millisecond}).Run(context.Background(), exe, args...)
	if !errs.Is(err, errs.ExecxTimeout) {
		t.Fatalf("超时应该返回 execx.timeout：%v", err)
	}
	// Run 会等子进程真正结束才返回；子进程原本要睡 30 秒，能很快返回说明它已经被杀掉了。
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("超时后子进程没有被及时结束，用了 %v", elapsed)
	}
	if res.ExitCode == 0 {
		t.Fatalf("被杀掉的进程退出码不应该是 0：%+v", res)
	}
}

func TestRunParentDeadlineIsTimeout(t *testing.T) {
	exe, args := helper(t, "sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := newHelperExecutor(Options{}).Run(ctx, exe, args...); !errs.Is(err, errs.ExecxTimeout) {
		t.Fatalf("调用方的期限到了也应该算超时：%v", err)
	}
}

func TestRunCanceled(t *testing.T) {
	exe, args := helper(t, "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := newHelperExecutor(Options{}).Run(ctx, exe, args...)
	if !errs.Is(err, errs.ExecxCanceled) {
		t.Fatalf("已取消时应该返回 execx.canceled：%v", err)
	}
	if res.ExitCode != -1 {
		t.Fatalf("没有启动的命令退出码应该是 -1：%+v", res)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel2()
	}()
	if _, err := newHelperExecutor(Options{}).Run(ctx2, exe, args...); !errs.Is(err, errs.ExecxCanceled) {
		t.Fatalf("运行中被取消应该返回 execx.canceled：%v", err)
	}
}

func TestRunOutputLimit(t *testing.T) {
	exe, args := helper(t, "big")
	res, err := newHelperExecutor(Options{MaxOutput: 100}).Run(context.Background(), exe, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !res.StdoutTruncated || !res.StderrTruncated {
		t.Fatalf("超过上限应该标记截断：%+v", res)
	}
	if !strings.HasPrefix(res.Stdout, strings.Repeat("a", 100)+truncatedNote) || strings.Count(res.Stdout, "a") != 100 {
		t.Fatalf("标准输出应该只保留 100 字节并注明截断：%q", res.Stdout)
	}
	if strings.Count(res.Stderr, "b") != 100 || !strings.HasSuffix(res.Stderr, truncatedNote) {
		t.Fatalf("错误输出应该只保留 100 字节并注明截断：%q", res.Stderr)
	}
}

func TestRunCleanEnv(t *testing.T) {
	t.Setenv("HOME", "/should/not/leak")
	exe, args := helper(t, "env")
	res, err := newHelperExecutor(Options{Env: []string{"VPSHUB_EXTRA=yes"}}).Run(context.Background(), exe, args...)
	if err != nil {
		t.Fatal(err)
	}
	want := "PATH=" + cleanPath + ";LANG=C.UTF-8;HOME=;EXTRA=yes"
	if res.Stdout != want {
		t.Fatalf("环境变量不对：\n得到 %q\n应为 %q", res.Stdout, want)
	}
}

func TestRunDir(t *testing.T) {
	dir := t.TempDir()
	exe, args := helper(t, "pwd")
	res, err := newHelperExecutor(Options{Dir: dir}).Run(context.Background(), exe, args...)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := filepath.EvalSymlinks(res.Stdout)
	want, _ := filepath.EvalSymlinks(dir)
	if got != want {
		t.Fatalf("工作目录不对：%q，应为 %q", got, want)
	}
}

func TestRunBadEnv(t *testing.T) {
	exe, args := helper(t, "echo")
	for _, bad := range []string{"NOEQUAL", "=x", "A B=1"} {
		if _, err := New(Options{Env: []string{bad}}).Run(context.Background(), exe, args...); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("环境变量 %q 应该被拒绝：%v", bad, err)
		}
	}
}

func TestRunNotAllowed(t *testing.T) {
	e := New(Options{Programs: map[string]string{"bad": "relative/path"}})
	for _, name := range []string{"", "sh", "./tool", "bin/tool", `bin\tool`, "bad"} {
		res, err := e.Run(context.Background(), name)
		if !errs.Is(err, errs.ExecxNotAllowed) {
			t.Fatalf("%q 应该返回 execx.not_allowed：%v", name, err)
		}
		if res.ExitCode != -1 {
			t.Fatalf("被拒绝的命令退出码应该是 -1：%+v", res)
		}
	}
	exe, _ := helper(t)
	unclean := filepath.Dir(exe) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(exe)
	if _, err := e.Run(context.Background(), unclean); !errs.Is(err, errs.ExecxNotAllowed) {
		t.Fatalf("不干净的绝对路径应该被拒绝：%v", err)
	}
}

func TestRunShortName(t *testing.T) {
	exe, args := helper(t, "echo", "short")
	e := newHelperExecutor(Options{Programs: map[string]string{"helper": exe}})
	res, err := e.Run(context.Background(), "helper", args...)
	if err != nil || res.Stdout != "short" {
		t.Fatalf("登记过的短名应该能执行：%+v %v", res, err)
	}
	// 没有指定登记表时用 config 的登记表：systemctl 在表里，测试机上没有这个程序也只会是启动失败，而不是被拒绝。
	_, err = New(Options{}).Run(context.Background(), "journalctl-not-registered")
	if !errs.Is(err, errs.ExecxNotAllowed) {
		t.Fatalf("config 登记表里没有的短名应该被拒绝：%v", err)
	}
}

func TestRunMissingProgram(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-program")
	res, err := New(Options{}).Run(context.Background(), missing)
	if !errs.Is(err, errs.ExecxFailed) || res.ExitCode != -1 {
		t.Fatalf("程序不存在时应该返回 execx.failed、退出码 -1：%+v %v", res, err)
	}
}

func TestPackageRun(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// 用默认设置启动测试程序自己：没有开关环境变量，TestHelperProcess 直接返回，测试程序正常结束。
	res, err := Run(context.Background(), exe, "-test.run=^TestHelperProcess$")
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("默认设置执行失败：%+v %v", res, err)
	}
	if _, err := Run(context.Background(), ""); !errs.Is(err, errs.ExecxNotAllowed) {
		t.Fatalf("空程序名应该被拒绝：%v", err)
	}
}

func TestTimeoutAndOutputDefaults(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want time.Duration
	}{{0, DefaultTimeout}, {-time.Second, DefaultTimeout}, {2 * time.Minute, DefaultTimeout}, {5 * time.Second, 5 * time.Second}}
	for _, c := range cases {
		if got := New(Options{Timeout: c.in}).timeout(); got != c.want {
			t.Fatalf("超时 %v 应为 %v，实际 %v", c.in, c.want, got)
		}
	}
	if New(Options{}).maxOutput() != DefaultMaxOutput || New(Options{MaxOutput: 10 << 20}).maxOutput() != DefaultMaxOutput || New(Options{MaxOutput: 10}).maxOutput() != 10 {
		t.Fatal("输出上限计算不对")
	}
}

func TestLimitedBuffer(t *testing.T) {
	b := &limitedBuffer{limit: 5}
	for _, s := range []string{"abc", "def", "", "ghi"} {
		n, err := b.Write([]byte(s))
		if err != nil || n != len(s) {
			t.Fatalf("Write 应该总是报告全部写入：%d %v", n, err)
		}
	}
	if b.buf.String() != "abcde" || !b.truncated {
		t.Fatalf("截断结果不对：%q %v", b.buf.String(), b.truncated)
	}
	empty := &limitedBuffer{limit: 5}
	if _, err := empty.Write(nil); err != nil || empty.truncated {
		t.Fatal("空写入不应该标记截断")
	}
}

func TestLastLinesAndDescribe(t *testing.T) {
	if got := lastLines("1\n2\n3\n4\n", 2); got != "3\n4" {
		t.Fatalf("lastLines 结果不对：%q", got)
	}
	if got := lastLines("", 3); got != "" {
		t.Fatalf("空输出应该返回空：%q", got)
	}
	fake := "FAKE_SECRET_describe_" + "x\"y"
	secret.RegisterRedact(fake)
	d := describe("/usr/bin/tool", []string{"--key", fake, "a b"})
	if strings.Contains(d, "FAKE_SECRET_describe_") || !strings.Contains(d, secret.Mask) || !strings.Contains(d, `"a b"`) {
		t.Fatalf("命令描述不对或没有打码：%s", d)
	}
}

func TestFake(t *testing.T) {
	var f Fake
	res, err := f.Run(context.Background(), "/usr/bin/anything", "x")
	if err != nil || res.ExitCode != 0 || res.Stdout != "" {
		t.Fatalf("没有预设时应该返回成功：%+v %v", res, err)
	}
	boom := errors.New("预设的错误")
	f.Set("/usr/bin/check", Result{Stdout: "检查结果", ExitCode: 1}, boom)
	res, err = f.Run(context.Background(), "/usr/bin/check", "-t", "/tmp/file")
	if !errors.Is(err, boom) || res.Stdout != "检查结果" || res.ExitCode != 1 {
		t.Fatalf("预设结果不对：%+v %v", res, err)
	}
	f.SetFunc("/usr/bin/dyn", func(_ context.Context, args []string) (Result, error) {
		return Result{Stdout: strings.Join(args, ",")}, nil
	})
	res, _ = f.Run(context.Background(), "/usr/bin/dyn", "a", "b")
	if res.Stdout != "a,b" {
		t.Fatalf("处理函数没有收到参数：%+v", res)
	}
	calls := f.Calls()
	if len(calls) != 3 || calls[1].Name != "/usr/bin/check" || strings.Join(calls[1].Args, " ") != "-t /tmp/file" {
		t.Fatalf("调用记录不对：%+v", calls)
	}
	calls[0].Args = append(calls[0].Args, "changed")
	if len(f.Calls()[0].Args) != 1 {
		t.Fatal("Calls 返回的不是副本")
	}
	f.Reset()
	if len(f.Calls()) != 0 {
		t.Fatal("Reset 没有清空调用记录")
	}
}
