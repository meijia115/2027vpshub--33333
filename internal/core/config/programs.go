package config

import "sort"

// programs 是允许执行的程序登记表：程序短名 → 绝对路径（03 号第三节第 1 条）。
// 本次只放 core 自己会用到的；业务模块要用的程序，以后由各模块交付时申请添加。
// 路径按 Debian 12 / Ubuntu 24 的位置写（这两个系统 /bin 已合并到 /usr/bin）。
var programs = map[string]string{
	"systemctl":   "/usr/bin/systemctl",
	"journalctl":  "/usr/bin/journalctl",
	"sshd":        "/usr/sbin/sshd",       // core/host：sshd -T 取实际生效的 SSH 端口
	"ss":          "/usr/bin/ss",          // core/host：查正在监听的 SSH 端口
	"timedatectl": "/usr/bin/timedatectl", // core/host：时间是否已同步
}

// Programs 返回允许执行的程序登记表的副本；调用方改动副本不会影响登记表本身。
func Programs() map[string]string {
	m := make(map[string]string, len(programs))
	for k, v := range programs {
		m[k] = v
	}
	return m
}

// ProgramPath 按短名查程序的绝对路径；没有登记时第二个返回值为 false。
func ProgramPath(name string) (string, bool) {
	p, ok := programs[name]
	return p, ok
}

// ProgramNames 按字母顺序返回已登记的程序短名，给文档和测试核对用。
func ProgramNames() []string {
	names := make([]string, 0, len(programs))
	for k := range programs {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
