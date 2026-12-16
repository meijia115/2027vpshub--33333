package svc

import (
	"context"
	"log/slog"
	"regexp"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/config"
	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/execx"
	"github.com/meijia115/2027vpshub/internal/core/safefile"
)

// 程序短名：execx 按 config 的登记表换成绝对路径，这里不写死路径（需求 F1-01）。
const (
	systemctl  = "systemctl"
	journalctl = "journalctl"
)

// unitSuffix 是服务文件的后缀；对外的名称可以带也可以不带，内部一律补上，避免同一个服务出现两种写法。
const unitSuffix = ".service"

// actionFix 是启停类操作失败时给用户的建议（开工包第三节第 4 条规则 4）。
const actionFix = "查看该服务的最近日志"

// namePattern 是服务名（去掉 .service 后）允许的写法：首字符不能是 -，防止被 systemctl 当成选项。
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$`)

// Manager 管理系统服务。字段都可以在 New 之后替换（例如测试里换成假的）。
type Manager struct {
	Runner  execx.Runner      // 执行 systemctl、journalctl
	Paths   config.Paths      // 取 SystemdUnitDir
	Applier *safefile.Applier // 写服务文件；为 nil 时按 Runner 和本 Manager 现场创建
	Logger  *slog.Logger      // 为 nil 时用 slog.Default()
}

// New 创建一个 Manager。Applier 的重载者就是 Manager 自己，所以 safefile 需要重载服务时也走这里的校验。
func New(r execx.Runner, p config.Paths) *Manager {
	m := &Manager{Runner: r, Paths: p}
	m.Applier = safefile.New(r, m)
	return m
}

// Start 启动服务。
func (m *Manager) Start(ctx context.Context, name string) error {
	return m.action(ctx, name, "start", "启动服务")
}

// Stop 停止服务。
func (m *Manager) Stop(ctx context.Context, name string) error {
	return m.action(ctx, name, "stop", "停止服务")
}

// Restart 重启服务。
func (m *Manager) Restart(ctx context.Context, name string) error {
	return m.action(ctx, name, "restart", "重启服务")
}

// Reload 重载服务：用 reload-or-restart，不支持重载的服务自动改为重启，调用方不用区分。
// 同时满足 safefile.Reloader 接口，改配置文件后由 safefile 调用。
func (m *Manager) Reload(ctx context.Context, name string) error {
	return m.action(ctx, name, "reload-or-restart", "重载服务")
}

// Enable 开启开机自启。只改自启，不顺带启动（不加 --now），启停由调用方明确决定。
func (m *Manager) Enable(ctx context.Context, name string) error {
	return m.action(ctx, name, "enable", "开启开机自启：服务")
}

// Disable 关闭开机自启。只改自启，不顺带停止。
func (m *Manager) Disable(ctx context.Context, name string) error {
	return m.action(ctx, name, "disable", "关闭开机自启：服务")
}

// DaemonReload 让 systemd 重新读取全部服务文件。
func (m *Manager) DaemonReload(ctx context.Context) error {
	if _, err := m.Runner.Run(ctx, systemctl, "daemon-reload"); err != nil {
		return errs.Wrap(err, errs.SvcActionFailed, "让系统重新读取服务文件失败", "请把日志发给我")
	}
	return nil
}

// action 校验名称后执行一个 systemctl 动作；失败时 What 写明是哪个动作、哪个服务，技术细节放 Detail。
func (m *Manager) action(ctx context.Context, name, verb, what string) error {
	unit, err := unitName(name)
	if err != nil {
		return err
	}
	if _, err := m.Runner.Run(ctx, systemctl, verb, unit); err != nil {
		return errs.Wrap(err, errs.SvcActionFailed, what+" "+unit+" 失败", actionFix)
	}
	return nil
}

// unitName 校验服务名并统一补上 .service 后缀。
func unitName(name string) (string, error) {
	base := strings.TrimSuffix(name, unitSuffix)
	if !namePattern.MatchString(base) {
		return "", errs.New(errs.SvcInvalidName, "", "").WithDetail("服务名称：" + name)
	}
	return base + unitSuffix, nil
}

// logger 返回要用的日志器。
func (m *Manager) logger() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}

// applier 返回要用的 safefile.Applier。
func (m *Manager) applier() *safefile.Applier {
	if m.Applier != nil {
		return m.Applier
	}
	return safefile.New(m.Runner, m)
}
