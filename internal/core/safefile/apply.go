package safefile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
)

// FilePlaceholder 是检查命令参数里代表"临时文件路径"的占位符。
// 例如 Check: []string{"/usr/local/bin/某软件", "-test", "-config", "{file}"}，执行时 {file} 换成临时文件的绝对路径。
const FilePlaceholder = "{file}"

// BackupSuffix 是旧文件备份的后缀：同目录 <文件名>.vpshub.bak，只保留最近一份。
const BackupSuffix = ".vpshub.bak"

// DefaultPerm 是没有指定权限时配置文件用的权限（02 号第一节：配置文件 0644）。
const DefaultPerm fs.FileMode = 0o644

// rollbackTimeout 是换回旧文件后再重载一次的最长时间。换回时不跟随调用方的取消，保证一定尝试换回。
const rollbackTimeout = 60 * time.Second

// maxCheckOutput 是写进错误详情的检查命令输出的最多字符数。
const maxCheckOutput = 2000

// Spec 描述一次配置文件修改（02 号第七节），字段只能加不能删。
type Spec struct {
	Path    string                          // 配置文件的绝对路径
	Content []byte                          // 新内容
	Perm    fs.FileMode                     // 新文件权限；为 0 时用 0644
	Check   []string                        // 检查命令：程序名 + 参数，参数里的 {file} 换成临时文件路径；为空表示不检查
	Reload  []string                        // 替换后要重载的服务名，按顺序重载；为空表示不重载
	Verify  func(ctx context.Context) error // 重载后检查服务是否正常；为 nil 表示不检查
}

// Reloader 负责重载服务。下一次由 core/svc 实现；本次测试用假的。
type Reloader interface {
	Reload(ctx context.Context, service string) error
}

// Applier 按宪法第 15 条的固定步骤修改配置文件。
type Applier struct {
	Runner   execx.Runner // 执行检查命令；Spec.Check 不为空时必须有
	Reloader Reloader     // 重载服务；Spec.Reload 不为空时必须有
}

// New 创建一个 Applier。
func New(runner execx.Runner, reloader Reloader) *Applier {
	return &Applier{Runner: runner, Reloader: reloader}
}

// pathLocks 让同一个文件同一时间只有一次修改在进行，避免两次修改互相覆盖备份。
var pathLocks sync.Map

func lockPath(path string) func() {
	v, _ := pathLocks.LoadOrStore(path, &sync.Mutex{})
	m := v.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// Apply 修改配置文件，步骤严格按宪法第 15 条：
// 写到同目录的临时文件 → 用检查命令检查临时文件 → 旧文件另存一份（<文件名>.vpshub.bak）→ 改名替换 →
// 重载服务 → 重载后检查 → 不正常就换回旧文件并再重载一次。原来没有这个文件的，失败时删掉新文件。
//
// 检查失败、替换失败时原文件没有被动过；重载失败、重载后检查失败时自动换回，返回的错误说明"已换回"；
// 换回也失败时返回 safefile.rollback_failed，提醒需要手动处理。
// 新文件、备份文件、换回的文件都保留原文件的属主和属组（Linux、macOS 上）；原来没有这个文件的按当前用户创建。
// 改属主失败当作写入失败，原文件不动。
func (a *Applier) Apply(ctx context.Context, spec Spec) error {
	perm, err := a.validate(spec)
	if err != nil {
		return err
	}
	unlock := lockPath(spec.Path)
	defer unlock()

	prev, err := readOld(spec.Path)
	if err != nil {
		return err
	}
	// 新文件保留原文件的属主和属组（原来没有这个文件时按当前用户创建）；改属主失败时原文件没动。
	tmp, err := writeTemp(spec.Path, spec.Content, perm, prev.owner)
	if err != nil {
		return err
	}
	if len(spec.Check) > 0 {
		if err := a.check(ctx, spec.Check, tmp); err != nil {
			removeQuietly(tmp)
			return err
		}
	}
	if prev.existed {
		if err := writeAtomic(spec.Path+BackupSuffix, prev.data, prev.perm, prev.owner); err != nil {
			removeQuietly(tmp)
			return errs.Wrap(err, errs.SafefileWriteFailed, "备份旧文件失败，原来的文件没有改动", "")
		}
	}
	if err := rename(tmp, spec.Path); err != nil {
		removeQuietly(tmp)
		return errs.Wrap(err, errs.SafefileWriteFailed, "替换文件失败，原来的文件没有改动", "")
	}
	syncDir(filepath.Dir(spec.Path))

	if err := a.reload(ctx, spec.Reload); err != nil {
		return a.rollback(ctx, spec, prev, errs.Wrap(err, errs.SafefileReloadFailed, "", ""))
	}
	if spec.Verify != nil {
		if err := spec.Verify(ctx); err != nil {
			return a.rollback(ctx, spec, prev, errs.Wrap(err, errs.SafefileVerifyFailed, "", ""))
		}
	}
	return nil
}

// validate 检查 Spec 是否完整、路径是否安全，返回实际要用的权限。
func (a *Applier) validate(spec Spec) (fs.FileMode, error) {
	bad := func(what string) (fs.FileMode, error) {
		return 0, errs.New(errs.CoreInvalidArgument, what, "请把日志发给我").WithDetail("文件：" + spec.Path)
	}
	p := spec.Path
	if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return bad("配置文件路径必须是干净的绝对路径")
	}
	if info, err := os.Lstat(p); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return bad("配置文件是软链接，为了不改到别处的文件，已拒绝")
		}
		if info.IsDir() {
			return bad("配置文件路径是一个目录")
		}
	}
	if spec.Perm&^fs.ModePerm != 0 {
		return bad("文件权限格式不对")
	}
	if len(spec.Check) > 0 && (spec.Check[0] == "" || a.Runner == nil) {
		return bad("检查命令不完整")
	}
	for _, s := range spec.Reload {
		if s == "" || a.Reloader == nil {
			return bad("要重载的服务不完整")
		}
	}
	if spec.Perm == 0 {
		return DefaultPerm, nil
	}
	return spec.Perm, nil
}

// oldFile 是改动前的文件，换回时按它原样恢复：existed 表示原来有没有这个文件；data、perm 是内容和权限；
// owner 是属主和属组，取不到时（例如 Windows 上）为 nil，表示不改属主。
type oldFile struct {
	existed bool
	data    []byte
	perm    fs.FileMode
	owner   *fileOwner
}

// readOld 读取旧文件的内容、权限和属主；文件不存在时 existed 为 false。
func readOld(path string) (oldFile, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return oldFile{}, nil
	}
	if err != nil {
		return oldFile{}, errs.Wrap(err, errs.SafefileWriteFailed, "读不到原来的配置文件，没有做任何改动", "")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return oldFile{}, errs.Wrap(err, errs.SafefileWriteFailed, "读不到原来的配置文件，没有做任何改动", "")
	}
	return oldFile{existed: true, data: data, perm: info.Mode().Perm(), owner: ownerOf(info)}, nil
}

// check 用检查命令检查临时文件。命令报错或退出码不是 0 都算没通过。
func (a *Applier) check(ctx context.Context, cmd []string, tmp string) error {
	args := make([]string, 0, len(cmd)-1)
	for _, s := range cmd[1:] {
		args = append(args, strings.ReplaceAll(s, FilePlaceholder, tmp))
	}
	res, err := a.Runner.Run(ctx, cmd[0], args...)
	if err == nil && res.ExitCode != 0 {
		err = errors.New("检查命令的退出码是 " + strconv.Itoa(res.ExitCode))
	}
	if err == nil {
		return nil
	}
	e := errs.Wrap(err, errs.SafefileCheckFailed, "", "")
	if out := strings.TrimSpace(res.Stderr + "\n" + res.Stdout); out != "" {
		e = e.WithDetail("检查输出：" + tail(out, maxCheckOutput))
	}
	return e
}

// reload 按顺序重载服务，遇到失败就停下。
func (a *Applier) reload(ctx context.Context, services []string) error {
	for _, s := range services {
		if err := a.Reloader.Reload(ctx, s); err != nil {
			return errs.Wrap(err, errs.SafefileReloadFailed, "", "").WithDetail("服务：" + s)
		}
	}
	return nil
}

// rollback 换回旧文件（原来没有就删掉新文件）并再重载一次。成功时返回原来的错误；换回也失败时返回
// safefile.rollback_failed，错误链里同时带着"新文件为什么失败"和"换回为什么失败"。
// 换回用的是和 WriteAtomicKeepOwner 相同的写法，属主用改动前记下的原属主（不从新文件上读，更可靠），
// 所以换回后的文件内容、权限、属主、属组都和改动前一致。
func (a *Applier) rollback(ctx context.Context, spec Spec, prev oldFile, cause *errs.Error) error {
	rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	var rbErr error
	if prev.existed {
		rbErr = writeAtomic(spec.Path, prev.data, prev.perm, prev.owner)
	} else if err := os.Remove(spec.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		rbErr = errs.Wrap(err, errs.SafefileWriteFailed, "删除新文件失败", "")
	}
	if rbErr == nil {
		rbErr = a.reload(rbCtx, spec.Reload)
	}
	if rbErr == nil {
		return cause
	}
	e := errs.New(errs.SafefileRollbackFailed, "", "").WithDetail("文件：" + spec.Path + "；新文件失败原因：" + cause.Error() + "；换回失败原因：" + rbErr.Error())
	e.Err = errors.Join(cause, rbErr)
	return e
}

// tail 取文字的最后 n 个字符。
func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "……" + string(r[len(r)-n:])
}
