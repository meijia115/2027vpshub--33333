//go:build !linux && !darwin

package safefile

import "io/fs"

// sysOwner 在 Linux、macOS 以外的系统（例如 Windows 开发机）上不取属主，一律返回 nil，表示不改属主。
// 正式程序只在 Linux 上运行；这个文件只为让 Windows 开发机也能编译和跑测试。
func sysOwner(fs.FileInfo) *fileOwner {
	return nil
}
