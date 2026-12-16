//go:build !linux && !darwin

package execx

import "os/exec"

// setProcessGroup 在其他系统上不做额外处理：超时或取消时由 exec 默认结束子进程本身。
// 面板只装在 Linux 上，这个文件只是让开发电脑（例如 Windows）也能编译和跑测试。
func setProcessGroup(cmd *exec.Cmd) {
	_ = cmd
}
