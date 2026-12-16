package host

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

// fallbackSSHPort 是三处都没取到时的兜底端口：宁可多放行一个 22，也不能让防火墙把 SSH 关掉、把人锁在外面。
const fallbackSSHPort = 22

// portSet 收集端口和每个端口的来源。
type portSet map[int][]string

// add 记下一个端口；同一来源只记一次。
func (s portSet) add(port int, source string) {
	if !slices.Contains(s[port], source) {
		s[port] = append(s[port], source)
	}
}

// SSHPorts 取当前 SSH 端口：sshd -T（失败时读 sshd_config）、已启用的 ssh.socket、ss 里 sshd 的监听端口，三处取并集。
// 某一处失败只跳过那一处；三处都没取到时返回 [22] 并标记 Fallback，永远不返回错误，调用方总能拿到至少一个端口。
func (p *Probe) SSHPorts(ctx context.Context) (SSHPorts, error) {
	set := portSet{}
	if !p.sshdT(ctx, set) {
		p.sshdConfig(set)
	}
	p.sshSocket(ctx, set)
	p.ssListen(ctx, set)
	if len(set) == 0 {
		return SSHPorts{
			Ports:    []int{fallbackSSHPort},
			Sources:  map[int][]string{fallbackSSHPort: {SSHSourceDefault}},
			Fallback: true,
		}, nil
	}
	ports := make([]int, 0, len(set))
	for port := range set {
		ports = append(ports, port)
	}
	slices.Sort(ports)
	return SSHPorts{Ports: ports, Sources: set}, nil
}

// sshdT 解析 sshd -T 的 port 行和带端口的 listenaddress 行；命令失败或一个端口都没有时返回 false，改读配置文件。
func (p *Probe) sshdT(ctx context.Context, set portSet) bool {
	if p.Runner == nil {
		return false
	}
	res, err := p.Runner.Run(ctx, "sshd", "-T")
	if err != nil {
		return false
	}
	found := false
	for _, line := range strings.Split(res.Stdout, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		var port int
		var ok bool
		switch strings.ToLower(f[0]) {
		case "port":
			port, ok = parsePort(f[1])
		case "listenaddress":
			port, ok = portOfAddr(f[1])
		}
		if ok {
			set.add(port, SSHSourceSSHDT)
			found = true
		}
	}
	return found
}

// sshSocket 只在 ssh.socket 处于 active 时采用它的 Listen 端口：Debian 12 上它通常没启用，没启用的配置不能算进去。
func (p *Probe) sshSocket(ctx context.Context, set portSet) {
	if p.Runner == nil {
		return
	}
	res, err := p.Runner.Run(ctx, "systemctl", "show", "ssh.socket", "--property=ActiveState", "--property=Listen")
	if err != nil {
		return
	}
	active := false
	var ports []int
	for _, line := range strings.Split(res.Stdout, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "ActiveState":
			active = v == "active"
		case "Listen":
			// 形如 "[::]:22 (Stream)"，可能一行多个；只取第一段地址。
			if f := strings.Fields(v); len(f) > 0 {
				if port, ok := portOfAddr(f[0]); ok {
					ports = append(ports, port)
				}
			}
		}
	}
	if !active {
		return
	}
	for _, port := range ports {
		set.add(port, SSHSourceSocket)
	}
}

// ssListen 解析 ss -Htlnp，只取进程名是 sshd 的监听端口。
func (p *Probe) ssListen(ctx context.Context, set portSet) {
	if p.Runner == nil {
		return
	}
	res, err := p.Runner.Run(ctx, "ss", "-Htlnp")
	if err != nil {
		return
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || !strings.Contains(line, `("sshd",`) {
			continue
		}
		if port, ok := portOfAddr(f[3]); ok {
			set.add(port, SSHSourceSS)
		}
	}
}

// portOfAddr 从 "0.0.0.0:22"、"[::]:22"、"*:22" 或单独的 "22" 里取端口。
// 不带方括号的 IPv6 地址（例如 2001:db8::1）没有端口，不能把最后一段当成端口。
func portOfAddr(s string) (int, bool) {
	switch {
	case strings.HasPrefix(s, "["):
		_, after, ok := strings.Cut(s, "]:")
		if !ok {
			return 0, false
		}
		s = after
	case strings.Count(s, ":") == 1:
		s = s[strings.Index(s, ":")+1:]
	case strings.Contains(s, ":"):
		return 0, false
	}
	return parsePort(s)
}

// parsePort 只接受 1～65535 的纯数字端口。
func parsePort(s string) (int, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, false
	}
	return n, true
}
