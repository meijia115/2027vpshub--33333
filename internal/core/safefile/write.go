package safefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// 下面几个变量是文件操作的入口；测试里会临时换成会失败（或只做记录）的函数，检查"改名失败""创建失败"
// "改属主失败"时是否正确收尾。chown 在测试里必须换成假的：CI 不是 root，不能真的把文件改给别的用户。
var (
	rename  = os.Rename
	link    = os.Link
	chown   = os.Chown
	ownerOf = sysOwner
)

// tempSuffix 是临时文件名的后缀格式（* 会换成随机字符）；临时文件放在目标文件的同一个目录里，改名替换才是原子的。
const tempSuffix = ".vpshub-tmp-*"

// fileOwner 是文件的属主和属组（uid/gid）。取不到时（例如 Windows 上）用 nil 表示"不改属主"。
type fileOwner struct {
	uid int
	gid int
}

// WriteAtomic 原子地写一个文件：先写同目录的临时文件并刷到硬盘（Sync），再改名替换。
// 中途失败不会留下写了一半的文件，原来的文件保持原样。给 master.key 以外的非配置文件用；
// 改配置文件必须用 Applier.Apply（宪法第 15 条）。
// 新文件属于当前用户；需要保留原文件属主时用 WriteAtomicKeepOwner。
func WriteAtomic(path string, data []byte, perm fs.FileMode) error {
	return writeAtomic(path, data, perm, nil)
}

// WriteAtomicKeepOwner 和 WriteAtomic 一样原子地写文件，另外保留原文件的属主和属组：
// 文件原来存在时，临时文件在改名替换之前先改成原文件的 uid/gid；原来不存在时按当前用户创建。
// 面板以 root 运行，不这样做的话，替换后文件会变成 root 所有，以普通用户身份运行的服务可能读不到自己的文件。
// 改属主失败当作写入失败：原文件不动，返回 safefile.write_failed。只在 Linux、macOS 上改属主，其他系统上不做。
func WriteAtomicKeepOwner(path string, data []byte, perm fs.FileMode) error {
	own, err := currentOwner(path)
	if err != nil {
		return err
	}
	return writeAtomic(path, data, perm, own)
}

// currentOwner 取已有文件的属主；文件不存在时返回 nil（按当前用户创建）。
func currentOwner(path string) (*fileOwner, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errs.Wrap(err, errs.SafefileWriteFailed, "读不到原来的文件，没有做任何改动", "")
	}
	return ownerOf(info), nil
}

// writeAtomic 是 WriteAtomic、WriteAtomicKeepOwner、Apply 的备份和换回共用的写法；own 为 nil 表示不改属主。
func writeAtomic(path string, data []byte, perm fs.FileMode, own *fileOwner) error {
	tmp, err := writeTemp(path, data, perm, own)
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
	tmp, err := writeTemp(path, data, perm, nil)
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

// writeTemp 在目标文件的同一目录写一个临时文件，设好属主（own 不为 nil 时）和权限并刷到硬盘，返回临时文件路径。
// 任何一步失败都删掉临时文件、返回 safefile.write_failed，目标文件完全没动。
func writeTemp(path string, data []byte, perm fs.FileMode, own *fileOwner) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errs.New(errs.CoreInvalidArgument, "文件路径必须是绝对路径", "").WithDetail(path)
	}
	dir, base := filepath.Split(path)
	f, err := os.CreateTemp(dir, "."+base+tempSuffix)
	if err != nil {
		return "", errs.Wrap(err, errs.SafefileWriteFailed, "", "")
	}
	tmp := f.Name()
	what, detail := "", ""
	_, werr := f.Write(data)
	if werr == nil && own != nil && !ownedBy(f, own) {
		// 先改属主再改权限：改属主时系统可能清掉 setuid、setgid 这类特殊权限位，后改权限才能保证最终权限和要求完全一致。
		if werr = chown(tmp, own.uid, own.gid); werr != nil {
			what = "新文件无法保留原文件的属主和属组，原来的文件没有改动"
			detail = "文件：" + path + "；原属主 uid=" + strconv.Itoa(own.uid) + "，gid=" + strconv.Itoa(own.gid)
		}
	}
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
		e := errs.Wrap(werr, errs.SafefileWriteFailed, what, "")
		if detail != "" {
			e = e.WithDetail(detail)
		}
		return "", e
	}
	return tmp, nil
}

// ownedBy 判断刚建好的临时文件是不是已经属于 own（例如原文件本来就属于当前用户），已经是就不用再改属主。
// 取不到临时文件的信息时按"不是"处理，照常改属主。
func ownedBy(f *os.File, own *fileOwner) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	cur := ownerOf(info)
	return cur != nil && *cur == *own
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
