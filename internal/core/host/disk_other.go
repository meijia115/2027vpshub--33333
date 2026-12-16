//go:build !linux && !darwin

package host

import "github.com/meijia115/2027vpshub/internal/core/errs"

// DiskFree 在 Linux、macOS 以外的系统上不支持：面板只跑在 Linux 上，这里只是为了在 Windows 上也能编译和跑测试。
func DiskFree(path string) (DiskInfo, error) {
	return DiskInfo{}, errs.New(errs.HostUnsupported, "", "").WithDetail("这个系统不支持读取硬盘容量；路径：" + path)
}
