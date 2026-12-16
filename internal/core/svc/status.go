package svc

import (
	"context"
	"strconv"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// Status 是一个服务当前的状态。服务没在运行是一种状态，不是错误。
type Status struct {
	Name          string // 带 .service 后缀的服务名
	Exists        bool   // 系统里有没有这个服务（LoadState 不是 not-found）
	LoadState     string // systemd 原样给出的 LoadState，例如 loaded、not-found、masked
	ActiveState   string // 运行状态，例如 active、inactive、failed、activating
	SubState      string // 子状态，例如 running、dead、exited
	UnitFileState string // 开机自启状态原文，例如 enabled、disabled、static
	Enabled       bool   // 是否开机自启（UnitFileState 是 enabled 或 enabled-runtime）
	MainPID       int    // 主进程号；没在运行时是 0
	Summary       string // 给人看的中文说明，例如“运行中”“已停止”“启动失败”“没有安装”
}

// statusProps 是 Status 要读取的属性，顺序就是命令参数的顺序。
var statusProps = []string{"LoadState", "ActiveState", "SubState", "UnitFileState", "MainPID"}

// Status 读取服务状态。用 systemctl show 而不是 is-active：show 在服务不存在、没运行时退出码也是 0，
// is-active 没运行时退出码是 3，会被 execx 当成失败。
func (m *Manager) Status(ctx context.Context, name string) (Status, error) {
	unit, err := unitName(name)
	if err != nil {
		return Status{}, err
	}
	props, err := m.show(ctx, unit, statusProps...)
	if err != nil {
		return Status{}, err
	}
	st := Status{
		Name:          unit,
		LoadState:     props["LoadState"],
		ActiveState:   props["ActiveState"],
		SubState:      props["SubState"],
		UnitFileState: props["UnitFileState"],
	}
	if st.LoadState == "" {
		return Status{}, errs.New(errs.SvcActionFailed, "读取服务 "+unit+" 的状态失败", "请把日志发给我").WithDetail("systemctl show 的输出里没有 LoadState")
	}
	if v := props["MainPID"]; v != "" {
		pid, err := strconv.Atoi(v)
		if err != nil || pid < 0 {
			return Status{}, errs.New(errs.SvcActionFailed, "读取服务 "+unit+" 的状态失败", "请把日志发给我").WithDetail("MainPID 不是数字：" + v)
		}
		st.MainPID = pid
	}
	st.Exists = st.LoadState != "not-found"
	st.Enabled = st.UnitFileState == "enabled" || st.UnitFileState == "enabled-runtime"
	st.Summary = summarize(st)
	return st, nil
}

// summarize 把 systemd 的英文状态换成中文说明。
func summarize(st Status) string {
	switch {
	case !st.Exists:
		return "没有安装"
	case st.LoadState == "masked":
		return "已被禁止启动"
	case st.LoadState != "loaded":
		return "服务文件有问题"
	}
	switch st.ActiveState {
	case "active":
		return "运行中"
	case "reloading":
		return "正在重载"
	case "activating":
		return "正在启动"
	case "deactivating":
		return "正在停止"
	case "failed":
		return "启动失败"
	case "inactive":
		return "已停止"
	}
	return "状态未知"
}

// show 执行 systemctl show 读取指定属性，返回 属性名→值。
func (m *Manager) show(ctx context.Context, unit string, props ...string) (map[string]string, error) {
	args := []string{"show", unit, "--no-pager"}
	for _, p := range props {
		args = append(args, "--property="+p)
	}
	res, err := m.Runner.Run(ctx, systemctl, args...)
	if err != nil {
		return nil, errs.Wrap(err, errs.SvcActionFailed, "读取服务 "+unit+" 的状态失败", "请把日志发给我")
	}
	out := map[string]string{}
	for _, line := range strings.Split(res.Stdout, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if ok {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out, nil
}
