package safefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// 下面几个变量是文件操作的入口；测试里会临时换成会失败的函数，检查"改名失败""创建失败"时是否正确收尾。
var (
	rename = os.Rename
	link   = os.Link
)

// tempSuffix 是临时文件名的后缀格式（* 会换成随机字符）；临时文件放在目标文件的同一个目录里，改名替换才是原子的。
const tempSuffix = ".vpshub-tmp-*"

// WriteAtomic 原子地写一个文件：先写同目录的临时文件并刷到硬盘（Sync），再改名替换。
// 中途失败不会留下写了一半的文件，原来的文件保持原样。给 master.key 以外的非配置文件用；
// 改配置文件必须用 Applier.Apply（宪法第 15 条）。
func WriteAtomic(path string, data []byte, perm fs.FileMode) error {
	tmp, err := writeTemp(path, data, perm)
	if err != nil {
		return err
	}
	if err := rename(tmp, path); err != nil {
		removeQuietly(tmp)
		return errs.Wrap(err, errs.SafefileWriteFailed, "", "")
	}
	syncDir(filepath.Dir(path))
	return nil
}

// CreateAtomic 只在文件不存在时原子地创建文件：先写好临时文件，再用硬链接放到目标位置。
// 硬链接在目标已存在时一定失败，所以两个进程同时创建时只有一个会成功，另一个收到包装了 fs.ErrExist 的错误，
// 已有的文件绝不会被覆盖（master.key 就靠这一点保证"绝不重新生成"）。
// 所在文件系统不支持硬链接时，改用"只在不存在时创建"方式直接写入。
func CreateAtomic(path string, data []byte, perm fs.FileMode) error {
	if _, err := os.Lstat(path); err == nil {
		return errs.Wrap(fs.ErrExist, errs.SafefileWriteFailed, "文件已经存在，没有改动它", "").WithDetail(path)
	}
	tmp, err := writeTemp(path, data, perm)
	if err != nil {
		return err
	}
	defer removeQuietly(tmp)
	err = link(tmp, path)
	if err == nil {
		syncDir(filepath.Dir(path))
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return errs.Wrap(err, errs.SafefileWriteFailed, "文件已经存在，没有改动它", "")
	}
	return createExclusive(path, data, perm)
}

// createExclusive 在不支持硬链接的文件系统上用 O_EXCL 创建文件；写失败时删掉，不留下不完整的文件。
func createExclusive(path string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return errs.Wrap(err, errs.SafefileWriteFailed, "", "")
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		removeQuietly(path)
		return errs.Wrap(werr, errs.SafefileWriteFailed, "", "")
	}
	syncDir(filepath.Dir(path))
	return nil
}

// writeTemp 在目标文件的同一目录写一个临时文件，设好权限并刷到硬盘，返回临时文件路径。
func writeTemp(path string, data []byte, perm fs.FileMode) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errs.New(errs.CoreInvalidArgument, "文件路径必须是绝对路径", "").WithDetail(path)
	}
	dir, base := filepath.Split(path)
	f, err := os.CreateTemp(dir, "."+base+tempSuffix)
	if err != nil {
		return "", errs.Wrap(err, errs.SafefileWriteFailed, "", "")
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if werr == nil {
		// 临时文件创建时是 0600；这里改成要求的权限。chmod 不受 umask 影响，权限和要求完全一致。
		werr = f.Chmod(perm)
	}
	if werr == nil {
		werr = f.Sync()
	}
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		removeQuietly(tmp)
		return "", errs.Wrap(werr, errs.SafefileWriteFailed, "", "")
	}
	return tmp, nil
}

// removeQuietly 删除临时文件。删除失败只会留下一个以 .vpshub-tmp- 结尾的隐藏文件，不影响正式文件，
// 而调用方此时已经在返回更重要的错误，所以这里不再另外报错。
func removeQuietly(path string) {
	_ = os.Remove(path)
}

// syncDir 把目录刷到硬盘，保证改名或创建在断电后也算数。Windows 不支持打开目录做 Sync，
// 部分文件系统也不支持；刷不了时文件内容本身已经 Sync 过，只是改名有极小概率在断电时丢失，所以忽略错误。
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
