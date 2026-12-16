//go:build linux || darwin

package execx

import (
	"os/exec"
	"syscall"
)

// setProcessGroup 让子进程自成一个进程组；超时或取消时杀掉整个进程组，
// 连同子进程再启动的孙进程一起结束，不留下残余进程。
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// 进程组编号取负数表示"整个进程组"。
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
