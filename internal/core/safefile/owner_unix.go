//go:build linux || darwin

package safefile

import (
	"io/fs"
	"syscall"
)

// sysOwner 从文件信息里取属主和属组（uid/gid）。文件系统没有提供这些信息时返回 nil，表示不改属主。
func sysOwner(info fs.FileInfo) *fileOwner {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return nil
	}
	return &fileOwner{uid: int(st.Uid), gid: int(st.Gid)}
}
