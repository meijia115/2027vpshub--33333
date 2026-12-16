package safefile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

const checker = "/opt/checker/check-config"

// fakeReloader 是假的服务重载：记下每次重载的服务名，按预设依次返回错误。
type fakeReloader struct {
	mu      sync.Mutex
	results []error
	calls   []string
	ctxErrs []error
}

func (r *fakeReloader) Reload(ctx context.Context, service string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, service)
	r.ctxErrs = append(r.ctxErrs, ctx.Err())
	if len(r.results) == 0 {
		return nil
	}
	err := r.results[0]
	r.results = r.results[1:]
	return err
}

func (r *fakeReloader) Calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// newFakeRunner 返回一个假执行器：检查命令读取临时文件，内容里有 BAD 就判为不通过。
func newFakeRunner() *execx.Fake {
	f := &execx.Fake{}
	f.SetFunc(checker, func(_ context.Context, args []string) (execx.Result, error) {
		data, err := os.ReadFile(args[1])
		if err != nil {
			return execx.Result{ExitCode: 2, Stderr: err.Error()}, nil
		}
		if strings.Contains(string(data), "BAD") {
			return execx.Result{ExitCode: 1, Stderr: "第 1 行有错误"}, nil
		}
		return execx.Result{Stdout: "配置正确"}, nil
	})
	return f
}

// setup 在临时目录里放一个旧配置文件，返回目录和文件路径。
func setup(t *testing.T, content string, perm fs.FileMode) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "app.conf")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), perm); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, perm); err != nil {
			t.Fatal(err)
		}
	}
	return dir, path
}

// assertFile 检查文件内容和权限（Windows 上不检查权限）。
func assertFile(t *testing.T, path, content string, perm fs.FileMode) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读不到 %s：%v", path, err)
	}
	if string(data) != content {
		t.Fatalf("%s 的内容应为 %q，实际 %q", path, content, data)
	}
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != perm {
		t.Fatalf("%s 的权限应为 %o，实际 %o", path, perm, info.Mode().Perm())
	}
}

// assertNoTemp 检查目录里没有留下临时文件。
func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".vpshub-tmp-") {
			t.Fatalf("留下了临时文件：%s", e.Name())
		}
	}
}

func spec(path, content string) Spec {
	return Spec{
		Path:    path,
		Content: []byte(content),
		Perm:    0o644,
		Check:   []string{checker, "--config", FilePlaceholder},
		Reload:  []string{"demo-service"},
	}
}

func TestApplySuccess(t *testing.T) {
	dir, path := setup(t, "old", 0o640)
	runner := newFakeRunner()
	reloader := &fakeReloader{}
	verified := false
	s := spec(path, "new")
	s.Verify = func(context.Context) error {
		verified = true
		assertFile(t, path, "new", 0o644)
		return nil
	}
	if err := New(runner, reloader).Apply(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "new", 0o644)
	assertFile(t, path+BackupSuffix, "old", 0o640)
	assertNoTemp(t, dir)
	if !verified {
		t.Fatal("重载后检查没有执行")
	}
	if got := reloader.Calls(); len(got) != 1 || got[0] != "demo-service" {
		t.Fatalf("重载调用不对：%v", got)
	}
	calls := runner.Calls()
	if len(calls) != 1 || calls[0].Name != checker || calls[0].Args[0] != "--config" {
		t.Fatalf("检查命令调用不对：%+v", calls)
	}
	tmp := calls[0].Args[1]
	if filepath.Dir(tmp) != dir || tmp == path || !strings.Contains(tmp, ".vpshub-tmp-") {
		t.Fatalf("检查的应该是同目录的临时文件：%q", tmp)
	}
}

func TestApplyNewFileAndDefaultPerm(t *testing.T) {
	dir, path := setup(t, "", 0)
	s := Spec{Path: path, Content: []byte("first")}
	if err := New(nil, nil).Apply(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "first", DefaultPerm)
	if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("原来没有文件时不应该生成备份")
	}
	assertNoTemp(t, dir)
}

func TestApplyBackupKeepsLatestOnly(t *testing.T) {
	_, path := setup(t, "v1", 0o644)
	a := New(newFakeRunner(), &fakeReloader{})
	if err := a.Apply(context.Background(), spec(path, "v2")); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(context.Background(), spec(path, "v3")); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "v3", 0o644)
	assertFile(t, path+BackupSuffix, "v2", 0o644)
}

// T-09：检查失败时原文件一点没动。
func TestApplyCheckFailedKeepsOld(t *testing.T) {
	dir, path := setup(t, "old", 0o640)
	reloader := &fakeReloader{}
	err := New(newFakeRunner(), reloader).Apply(context.Background(), spec(path, "BAD config"))
	if !errs.Is(err, errs.SafefileCheckFailed) {
		t.Fatalf("应该返回 safefile.check_failed：%v", err)
	}
	if !strings.Contains(err.Error(), "第 1 行有错误") {
		t.Fatalf("错误详情里应该带检查输出：%v", err)
	}
	assertFile(t, path, "old", 0o640)
	assertNoTemp(t, dir)
	if _, err := os.Stat(path + BackupSuffix); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("检查没通过时不应该动备份")
	}
	if len(reloader.Calls()) != 0 {
		t.Fatal("检查没通过时不应该重载服务")
	}
}

func TestApplyCheckRunnerError(t *testing.T) {
	_, path := setup(t, "old", 0o644)
	runner := &execx.Fake{}
	runner.Set(checker, execx.Result{}, errs.New(errs.ExecxTimeout, "", ""))
	err := New(runner, &fakeReloader{}).Apply(context.Background(), spec(path, "new"))
	if !errs.Is(err, errs.SafefileCheckFailed) || !errs.Is(err, errs.ExecxTimeout) {
		t.Fatalf("检查命令本身出错也算检查失败，并保留原因：%v", err)
	}
	assertFile(t, path, "old", 0o644)
}

// T-09：替换（改名）失败时原文件一点没动。
func TestApplyRenameFailedKeepsOld(t *testing.T) {
	dir, path := setup(t, "old", 0o640)
	saved := rename
	defer func() { rename = saved }()
	rename = func(from, to string) error {
		if to == path {
			return errors.New("模拟改名失败")
		}
		return saved(from, to)
	}
	reloader := &fakeReloader{}
	err := New(newFakeRunner(), reloader).Apply(context.Background(), spec(path, "new"))
	if !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("应该返回 safefile.write_failed：%v", err)
	}
	assertFile(t, path, "old", 0o640)
	assertNoTemp(t, dir)
	if len(reloader.Calls()) != 0 {
		t.Fatal("替换失败时不应该重载服务")
	}
}

func TestApplyBackupFailedKeepsOld(t *testing.T) {
	dir, path := setup(t, "old", 0o640)
	saved := rename
	defer func() { rename = saved }()
	rename = func(from, to string) error {
		if to == path+BackupSuffix {
			return errors.New("模拟备份失败")
		}
		return saved(from, to)
	}
	err := New(newFakeRunner(), &fakeReloader{}).Apply(context.Background(), spec(path, "new"))
	if !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("应该返回 safefile.write_failed：%v", err)
	}
	assertFile(t, path, "old", 0o640)
	assertNoTemp(t, dir)
}

// T-09：重载失败时换回旧文件，并再重载一次。
func TestApplyReloadFailedRollsBack(t *testing.T) {
	dir, path := setup(t, "old", 0o640)
	reloader := &fakeReloader{results: []error{errors.New("服务起不来")}}
	err := New(newFakeRunner(), reloader).Apply(context.Background(), spec(path, "new"))
	if !errs.Is(err, errs.SafefileReloadFailed) {
		t.Fatalf("应该返回 safefile.reload_failed：%v", err)
	}
	assertFile(t, path, "old", 0o640)
	assertNoTemp(t, dir)
	if got := reloader.Calls(); len(got) != 2 {
		t.Fatalf("换回后应该再重载一次，实际重载 %v", got)
	}
}

// T-09：重载后检查失败时换回旧文件，并再重载一次。
func TestApplyVerifyFailedRollsBack(t *testing.T) {
	dir, path := setup(t, "old", 0o600)
	reloader := &fakeReloader{}
	s := spec(path, "new")
	s.Verify = func(context.Context) error { return errors.New("服务不正常") }
	err := New(newFakeRunner(), reloader).Apply(context.Background(), s)
	if !errs.Is(err, errs.SafefileVerifyFailed) {
		t.Fatalf("应该返回 safefile.verify_failed：%v", err)
	}
	assertFile(t, path, "old", 0o600)
	assertNoTemp(t, dir)
	if got := reloader.Calls(); len(got) != 2 {
		t.Fatalf("换回后应该再重载一次，实际重载 %v", got)
	}
}

func TestApplyNewFileFailureRemovesIt(t *testing.T) {
	dir, path := setup(t, "", 0)
	reloader := &fakeReloader{}
	s := spec(path, "new")
	s.Verify = func(context.Context) error { return errors.New("服务不正常") }
	err := New(newFakeRunner(), reloader).Apply(context.Background(), s)
	if !errs.Is(err, errs.SafefileVerifyFailed) {
		t.Fatalf("应该返回 safefile.verify_failed：%v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("原来没有文件时，失败后应该删掉新文件")
	}
	assertNoTemp(t, dir)
	if len(reloader.Calls()) != 2 {
		t.Fatal("删掉新文件后应该再重载一次")
	}
}

func TestApplyRollbackIgnoresCallerCancel(t *testing.T) {
	_, path := setup(t, "old", 0o644)
	reloader := &fakeReloader{}
	ctx, cancel := context.WithCancel(context.Background())
	s := spec(path, "new")
	s.Verify = func(context.Context) error {
		cancel()
		return context.Canceled
	}
	err := New(newFakeRunner(), reloader).Apply(ctx, s)
	if !errs.Is(err, errs.SafefileVerifyFailed) {
		t.Fatalf("应该返回 safefile.verify_failed：%v", err)
	}
	assertFile(t, path, "old", 0o644)
	reloader.mu.Lock()
	defer reloader.mu.Unlock()
	if len(reloader.ctxErrs) != 2 || reloader.ctxErrs[1] != nil {
		t.Fatalf("调用方取消后，换回时的重载仍然要执行：%v", reloader.ctxErrs)
	}
}

func TestApplyRollbackReloadFails(t *testing.T) {
	_, path := setup(t, "old", 0o644)
	reloader := &fakeReloader{results: []error{errors.New("第一次失败"), errors.New("第二次也失败")}}
	err := New(newFakeRunner(), reloader).Apply(context.Background(), spec(path, "new"))
	if !errs.Is(err, errs.SafefileRollbackFailed) {
		t.Fatalf("换回后重载也失败时应该返回 safefile.rollback_failed：%v", err)
	}
	if !errs.Is(err, errs.SafefileReloadFailed) {
		t.Fatalf("错误链里应该保留新文件失败的原因：%v", err)
	}
	if !strings.Contains(err.Error(), "第一次失败") || !strings.Contains(err.Error(), "第二次也失败") {
		t.Fatalf("错误详情里应该同时写明两次失败的原因：%v", err)
	}
	assertFile(t, path, "old", 0o644)
}

func TestApplyRollbackWriteFails(t *testing.T) {
	_, path := setup(t, "old", 0o644)
	saved := rename
	defer func() { rename = saved }()
	toPath := 0
	rename = func(from, to string) error {
		if to == path {
			toPath++
			if toPath == 2 {
				return errors.New("模拟换回失败")
			}
		}
		return saved(from, to)
	}
	s := spec(path, "new")
	s.Verify = func(context.Context) error { return errors.New("服务不正常") }
	err := New(newFakeRunner(), &fakeReloader{}).Apply(context.Background(), s)
	if !errs.Is(err, errs.SafefileRollbackFailed) || !errs.Is(err, errs.SafefileVerifyFailed) {
		t.Fatalf("换回失败时应该返回 safefile.rollback_failed 并保留原因：%v", err)
	}
	// 换回失败时备份仍在，手动处理时可以用它恢复。
	assertFile(t, path+BackupSuffix, "old", 0o644)
}

func TestApplyValidate(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "a.conf")
	runner, reloader := newFakeRunner(), &fakeReloader{}
	cases := []struct {
		name string
		a    *Applier
		s    Spec
	}{
		{"相对路径", New(runner, reloader), Spec{Path: "a.conf"}},
		{"空路径", New(runner, reloader), Spec{}},
		{"不干净的路径", New(runner, reloader), Spec{Path: dir + string(filepath.Separator) + "." + string(filepath.Separator) + "a.conf"}},
		{"路径是目录", New(runner, reloader), Spec{Path: dir}},
		{"权限格式不对", New(runner, reloader), Spec{Path: good, Perm: fs.ModeDir | 0o644}},
		{"没有执行器", New(nil, reloader), Spec{Path: good, Check: []string{checker}}},
		{"检查命令为空", New(runner, reloader), Spec{Path: good, Check: []string{""}}},
		{"没有重载器", New(runner, nil), Spec{Path: good, Reload: []string{"x"}}},
		{"服务名为空", New(runner, reloader), Spec{Path: good, Reload: []string{""}}},
	}
	for _, c := range cases {
		if err := c.a.Apply(context.Background(), c.s); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("%s：应该返回 core.invalid_argument：%v", c.name, err)
		}
	}
	if _, err := os.Stat(good); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("参数不对时不应该写任何文件")
	}
}

func TestApplyRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.conf")
	if err := os.WriteFile(target, []byte("real"), 0o644); err != nil {
		t.Fatal(err)
	}
	lnk := filepath.Join(dir, "link.conf")
	if err := os.Symlink(target, lnk); err != nil {
		t.Skipf("这台电脑不能建软链接，跳过：%v", err)
	}
	err := New(nil, nil).Apply(context.Background(), Spec{Path: lnk, Content: []byte("x")})
	if !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("软链接应该被拒绝：%v", err)
	}
	assertFile(t, target, "real", 0o644)
}

func TestApplyMissingDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-dir", "a.conf")
	err := New(nil, nil).Apply(context.Background(), Spec{Path: path, Content: []byte("x")})
	if !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("目录不存在时应该返回 safefile.write_failed：%v", err)
	}
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.bin")
	if err := WriteAtomic(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "one", 0o600)
	if err := WriteAtomic(path, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "two", 0o644)
	assertNoTemp(t, dir)
}

func TestWriteAtomicErrors(t *testing.T) {
	dir := t.TempDir()
	if err := WriteAtomic("relative.bin", []byte("x"), 0o600); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("相对路径应该被拒绝：%v", err)
	}
	if err := WriteAtomic(filepath.Join(dir, "missing", "x.bin"), []byte("x"), 0o600); !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("目录不存在时应该返回 safefile.write_failed：%v", err)
	}
	path := filepath.Join(dir, "keep.bin")
	if err := WriteAtomic(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := rename
	defer func() { rename = saved }()
	rename = func(string, string) error { return errors.New("模拟改名失败") }
	if err := WriteAtomic(path, []byte("lost"), 0o600); !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("改名失败时应该返回 safefile.write_failed：%v", err)
	}
	assertFile(t, path, "keep", 0o600)
	assertNoTemp(t, dir)
}

func TestCreateAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.key")
	if err := CreateAtomic(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "first", 0o600)
	err := CreateAtomic(path, []byte("second"), 0o600)
	if !errors.Is(err, fs.ErrExist) || !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("文件已存在时应该返回 fs.ErrExist：%v", err)
	}
	assertFile(t, path, "first", 0o600)
	assertNoTemp(t, dir)
}

func TestCreateAtomicLinkRace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "race.key")
	saved := link
	defer func() { link = saved }()
	// 模拟检查"不存在"之后、建链接之前，另一个进程抢先创建了文件。
	link = func(from, to string) error {
		if err := os.WriteFile(to, []byte("other"), 0o600); err != nil {
			return err
		}
		return saved(from, to)
	}
	err := CreateAtomic(path, []byte("mine"), 0o600)
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("被抢先创建时应该返回 fs.ErrExist：%v", err)
	}
	assertFile(t, path, "other", 0o600)
	assertNoTemp(t, dir)
}

func TestCreateAtomicWithoutHardLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nolink.key")
	saved := link
	defer func() { link = saved }()
	link = func(string, string) error { return errors.New("这个文件系统不支持硬链接") }
	if err := CreateAtomic(path, []byte("fallback"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "fallback", 0o600)
	assertNoTemp(t, dir)

	// 退而求其次的写法同样不覆盖已有文件。
	other := filepath.Join(dir, "exists.key")
	link = func(_, to string) error {
		if err := os.WriteFile(to, []byte("other"), 0o600); err != nil {
			return err
		}
		return errors.New("这个文件系统不支持硬链接")
	}
	err := CreateAtomic(other, []byte("mine"), 0o600)
	if !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("应该返回 safefile.write_failed：%v", err)
	}
	assertFile(t, other, "other", 0o600)
}

func TestCreateAtomicErrors(t *testing.T) {
	if err := CreateAtomic("relative.key", []byte("x"), 0o600); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("相对路径应该被拒绝：%v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing", "x.key")
	if err := CreateAtomic(missing, []byte("x"), 0o600); !errs.Is(err, errs.SafefileWriteFailed) {
		t.Fatalf("目录不存在时应该返回 safefile.write_failed：%v", err)
	}
}

func TestTail(t *testing.T) {
	if got := tail("短", 5); got != "短" {
		t.Fatalf("短内容不应截断：%q", got)
	}
	if got := tail("一二三四五", 2); got != "……四五" {
		t.Fatalf("应该保留最后的字符：%q", got)
	}
}
