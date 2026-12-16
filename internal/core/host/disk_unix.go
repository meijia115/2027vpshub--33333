//go:build linux || darwin

package host

import (
	"syscall"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// DiskFree 返回 path 所在硬盘的总量和普通用户可用量，单位字节。
// Statfs_t 里 Bsize、Blocks、Bavail 的类型随系统和 CPU 不同（int64、uint32、uint64 都有），
// 统一先转成 uint64 再相乘，保证各平台都能编译、不会溢出成负数。
func DiskFree(path string) (DiskInfo, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return DiskInfo{}, errs.Wrap(err, errs.HostReadFailed, "", "").WithDetail("路径：" + path)
	}
	bs := uint64(st.Bsize)
	return DiskInfo{Total: uint64(st.Blocks) * bs, Available: uint64(st.Bavail) * bs}, nil
}
