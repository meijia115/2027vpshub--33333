package host

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// minVersions 是支持的系统和最低版本（宪法第 2 条）：只支持 Debian 12+ 和 Ubuntu 24.04+。
var minVersions = map[string][]int{
	"debian": {12},
	"ubuntu": {24, 4},
}

// OS 读取 os-release，返回系统名称、版本和是否受支持。
func (p *Probe) OS(ctx context.Context) (OSInfo, error) {
	data, err := os.ReadFile(p.Paths.OSRelease)
	if err != nil {
		return OSInfo{}, readFailed(err, p.Paths.OSRelease)
	}
	kv := parseOSRelease(string(data))
	info := OSInfo{ID: kv["ID"], VersionID: kv["VERSION_ID"], PrettyName: kv["PRETTY_NAME"]}
	if info.ID == "" {
		return OSInfo{}, errs.New(errs.HostReadFailed, "", "").WithDetail("os-release 里没有 ID：" + p.Paths.OSRelease)
	}
	info.Supported = supported(info.ID, info.VersionID)
	return info, nil
}

// parseOSRelease 解析 KEY=VALUE 格式；值两边的单引号或双引号去掉，双引号里的反斜杠转义还原。
func parseOSRelease(s string) map[string]string {
	kv := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		kv[strings.TrimSpace(k)] = unquote(strings.TrimSpace(v))
	}
	return kv
}

// unquote 去掉值两边成对的引号。
func unquote(v string) string {
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		inner := v[1 : len(v)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
				i++
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	return v
}

// supported 判断系统是否受支持。版本按数字逐段比较，所以 "9" 不会被当成比 "12" 大。
func supported(id, version string) bool {
	want, ok := minVersions[id]
	if !ok {
		return false
	}
	got, ok := parseVersion(version)
	if !ok {
		return false
	}
	return compareVersion(got, want) >= 0
}

// parseVersion 把 "24.04" 这样的版本号拆成数字；有任何一段不是数字就算不认识。
func parseVersion(v string) ([]int, bool) {
	if v == "" {
		return nil, false
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, s := range parts {
		if s == "" || strings.Trim(s, "0123456789") != "" {
			return nil, false
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// compareVersion 逐段比较，缺的段当 0。
func compareVersion(a, b []int) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// readFailed 生成“读取主机信息失败”的统一错误，并记下是哪个文件。
func readFailed(err error, path string) error {
	return errs.Wrap(err, errs.HostReadFailed, "", "").WithDetail("文件：" + path)
}
