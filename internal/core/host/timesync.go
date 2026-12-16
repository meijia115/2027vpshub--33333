package host

import (
	"context"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// TimeSync 用 timedatectl 查时间是否已同步、是否开了自动对时。时间不准会让证书申请和两步验证失败，所以概览页要显示它。
// 命令失败或输出看不懂时返回 Known=false 和 host.read_failed；Snapshot 只把它记在这一项上，不算整体失败。
func (p *Probe) TimeSync(ctx context.Context) (TimeSync, error) {
	if p.Runner == nil {
		return TimeSync{}, errs.New(errs.HostReadFailed, "", "").WithDetail("没有设置执行器，查不到时间同步状态")
	}
	res, err := p.Runner.Run(ctx, "timedatectl", "show", "--property=NTPSynchronized", "--property=NTP")
	if err != nil {
		return TimeSync{}, errs.Wrap(err, errs.HostReadFailed, "", "").WithDetail("timedatectl 查询失败")
	}
	var ts TimeSync
	var gotSync, gotNTP bool
	for _, line := range strings.Split(res.Stdout, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		b, ok := yesNo(v)
		if !ok {
			continue
		}
		switch k {
		case "NTPSynchronized":
			ts.Synchronized, gotSync = b, true
		case "NTP":
			ts.NTPEnabled, gotNTP = b, true
		}
	}
	if !gotSync || !gotNTP {
		return TimeSync{}, errs.New(errs.HostReadFailed, "", "").WithDetail("timedatectl 输出里缺少 NTPSynchronized 或 NTP")
	}
	ts.Known = true
	return ts, nil
}

// yesNo 解析 systemd 的 yes/no 写法。
func yesNo(v string) (bool, bool) {
	switch strings.TrimSpace(v) {
	case "yes":
		return true, true
	case "no":
		return false, true
	}
	return false, false
}
