package host

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxIncludeDepth 限制 Include 套 Include 的层数，防止配置里互相包含导致死循环。
const maxIncludeDepth = 8

// sshdConfig 在 sshd -T 取不到时兜底：读 sshd_config 及其 Include 的文件里的 Port 和带端口的 ListenAddress。
// 只读不写；读不到就跳过，交给另外两处来源。
func (p *Probe) sshdConfig(set portSet) {
	seen := map[string]bool{}
	p.readSSHDConfig(p.Paths.SSHDConfig, set, seen, 0)
}

// readSSHDConfig 读取一个配置文件；遇到 Include 时按 sshd 的规则展开（相对路径相对于 sshd_config 所在目录，可以用通配符）。
func (p *Probe) readSSHDConfig(path string, set portSet, seen map[string]bool, depth int) {
	if depth > maxIncludeDepth || seen[path] {
		return
	}
	seen[path] = true
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		// sshd 允许 "Port 22"，也允许 "Port=22"。
		f := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == '=' || r == '\r' })
		if len(f) < 2 {
			continue
		}
		switch strings.ToLower(f[0]) {
		case "port":
			for _, v := range f[1:] {
				if port, ok := parsePort(v); ok {
					set.add(port, SSHSourceSSHDConfig)
				}
			}
		case "listenaddress":
			if port, ok := portOfAddr(f[1]); ok {
				set.add(port, SSHSourceSSHDConfig)
			}
		case "include":
			for _, pattern := range f[1:] {
				for _, inc := range p.includeFiles(pattern) {
					p.readSSHDConfig(inc, set, seen, depth+1)
				}
			}
		}
	}
}

// includeFiles 把 Include 的写法换成本机文件列表。配置里的绝对路径是 Linux 写法（以 / 开头），
// 要接到 Paths.Root 下面，这样测试用 ForRoot 时也只会读临时目录里的假文件。
func (p *Probe) includeFiles(pattern string) []string {
	var full string
	if strings.HasPrefix(pattern, "/") {
		full = filepath.Join(p.Paths.Root, filepath.FromSlash(pattern))
	} else {
		full = filepath.Join(filepath.Dir(p.Paths.SSHDConfig), filepath.FromSlash(pattern))
	}
	matches, err := filepath.Glob(full)
	if err != nil {
		return nil
	}
	slices.Sort(matches)
	return matches
}
