package host

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// Memory 读取 meminfo，返回总内存、可用内存、虚拟内存总量和剩余，单位字节。
// 缺 MemAvailable 时直接算读取失败：下一步 jobs 靠它判断“内存够不够”，拿 MemFree 冒充会把缓存算成不可用，判断失真。
func (p *Probe) Memory(ctx context.Context) (MemInfo, error) {
	data, err := os.ReadFile(p.Paths.MemInfo)
	if err != nil {
		return MemInfo{}, readFailed(err, p.Paths.MemInfo)
	}
	vals, err := parseMemInfo(string(data))
	if err != nil {
		return MemInfo{}, errs.Wrap(err, errs.HostReadFailed, "", "").WithDetail("文件：" + p.Paths.MemInfo)
	}
	for _, k := range []string{"MemTotal", "MemAvailable"} {
		if _, ok := vals[k]; !ok {
			return MemInfo{}, errs.New(errs.HostReadFailed, "", "").WithDetail("meminfo 里没有 " + k + "：" + p.Paths.MemInfo)
		}
	}
	// 没开虚拟内存的机器 SwapTotal、SwapFree 也会写 0；万一缺这两项，按 0 处理不影响判断。
	return MemInfo{
		Total:     vals["MemTotal"],
		Available: vals["MemAvailable"],
		SwapTotal: vals["SwapTotal"],
		SwapFree:  vals["SwapFree"],
	}, nil
}

// parseMemInfo 解析 "MemTotal:  2048000 kB" 这样的行，只取需要的四项，换算成字节。
func parseMemInfo(s string) (map[string]uint64, error) {
	want := map[string]bool{"MemTotal": true, "MemAvailable": true, "SwapTotal": true, "SwapFree": true}
	out := map[string]uint64{}
	for _, line := range strings.Split(s, "\n") {
		k, rest, ok := strings.Cut(line, ":")
		if !ok || !want[strings.TrimSpace(k)] {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return nil, errs.New(errs.HostReadFailed, "", "").WithDetail("meminfo 这一行没有数值：" + line)
		}
		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return nil, err
		}
		if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
			n *= 1024
		}
		out[strings.TrimSpace(k)] = n
	}
	return out, nil
}
