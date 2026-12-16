package svc

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/meijia115/2027vpshub/internal/core/errs"
	"github.com/meijia115/2027vpshub/internal/core/safefile"
)

// UnitPerm 是服务文件的权限：systemd 要求谁都能读，所以服务文件里绝不能写秘密（宪法第 23 条）。
const UnitPerm fs.FileMode = 0o644

// unitHeader 是生成的服务文件第一行，提醒人不要手动改（下次写入会被覆盖）。
const unitHeader = "# 由 VPS Hub 生成，请不要手动修改，改了会被覆盖\n"

// allowedTypes 是允许的 Type。不收 oneshot：它和统一写死的 Restart=always 冲突，systemd 会拒绝。
var allowedTypes = map[string]bool{"simple": true, "exec": true, "forking": true, "notify": true}

// UnitSpec 描述一个要写入的服务文件。故意没有“直接写环境变量值”的字段：服务文件 0644 谁都能读，
// 需要秘密的软件一律用 EnvironmentFile 指向 0600 的文件（宪法第 23 条）。
// 重启策略（StartLimitIntervalSec=0、Restart=always、RestartSec=3）和 WantedBy=multi-user.target 统一写死，调用方不能改。
type UnitSpec struct {
	Name             string   // 服务名，带不带 .service 都可以
	Description      string   // 中文说明，不能为空
	ExecStart        []string // 程序绝对路径 + 参数列表；参数自动加引号转义
	User             string   // 运行用户；空表示 root
	Group            string   // 运行组；空表示 root
	WorkingDirectory string   // 工作目录；可空
	EnvironmentFile  string   // 环境变量文件（应为 0600）；可空
	After            []string // 在这些单元之后启动；可空
	Wants            []string // 希望一起启动的单元；可空
	Type             string   // 启动类型，默认 simple；可选 simple、exec、forking、notify
}

// RenderUnit 按固定模板生成服务文件内容（LF 换行）。任何字段不合格都返回 svc.invalid_unit，不生成半截内容。
func RenderUnit(u UnitSpec) ([]byte, error) {
	if _, err := unitName(u.Name); err != nil {
		return nil, err
	}
	if u.Description == "" {
		return nil, invalidUnit("Description", "不能为空")
	}
	if err := checkText("Description", u.Description); err != nil {
		return nil, err
	}
	if len(u.ExecStart) == 0 {
		return nil, invalidUnit("ExecStart", "不能为空")
	}
	if err := checkPath("ExecStart", u.ExecStart[0]); err != nil {
		return nil, err
	}
	for _, a := range u.ExecStart[1:] {
		if hasControl(a) {
			return nil, invalidUnit("ExecStart", "参数不能包含换行、回车等控制字符")
		}
	}
	for field, v := range map[string]string{"User": u.User, "Group": u.Group} {
		if v != "" && (hasControl(v) || !accountPattern.MatchString(v)) {
			return nil, invalidUnit(field, "用户名或组名的写法不对")
		}
	}
	for field, v := range map[string]string{"WorkingDirectory": u.WorkingDirectory, "EnvironmentFile": u.EnvironmentFile} {
		if v == "" {
			continue
		}
		if err := checkPath(field, v); err != nil {
			return nil, err
		}
	}
	for field, list := range map[string][]string{"After": u.After, "Wants": u.Wants} {
		for _, d := range list {
			if hasControl(d) || !depPattern.MatchString(d) {
				return nil, invalidUnit(field, "依赖的单元名写法不对")
			}
		}
	}
	typ := u.Type
	if typ == "" {
		typ = "simple"
	}
	if !allowedTypes[typ] {
		return nil, invalidUnit("Type", "只能是 simple、exec、forking、notify 之一")
	}
	return []byte(render(u, typ)), nil
}

// render 拼出服务文件内容；调用前所有字段已经校验过。
func render(u UnitSpec, typ string) string {
	var b strings.Builder
	line := func(k, v string) {
		if v != "" {
			b.WriteString(k + "=" + v + "\n")
		}
	}
	b.WriteString(unitHeader)
	b.WriteString("[Unit]\n")
	line("Description", escapeSpecifier(u.Description))
	line("After", strings.Join(u.After, " "))
	line("Wants", strings.Join(u.Wants, " "))
	line("StartLimitIntervalSec", "0")
	b.WriteString("\n[Service]\n")
	line("Type", typ)
	line("User", u.User)
	line("Group", u.Group)
	line("WorkingDirectory", u.WorkingDirectory)
	line("EnvironmentFile", u.EnvironmentFile)
	cmd := []string{u.ExecStart[0]}
	for _, a := range u.ExecStart[1:] {
		cmd = append(cmd, quoteArg(a))
	}
	line("ExecStart", strings.Join(cmd, " "))
	line("Restart", "always")
	line("RestartSec", "3")
	b.WriteString("\n[Install]\n")
	line("WantedBy", "multi-user.target")
	return b.String()
}

// WriteUnit 生成并写入服务文件 SystemdUnitDir/<名称>.service（0644），走 safefile 的固定步骤。
// 不设 Check：safefile 的临时文件名不以 .service 结尾，systemd 的检查工具不认。改为在 Verify 里
// daemon-reload 后确认 LoadState=loaded，不是就算检查失败，safefile 自动换回旧文件（原来没有就删掉）。
// Spec.Reload 留空：只写文件不重启服务，要不要重启由调用方决定。
// 失败时返回 svc.invalid_unit（内容不合格，文件没动）或 safefile 的错误；Apply 失败后再 daemon-reload 一次
// （尽力而为，失败只写日志），让 systemd 读到换回后的文件。
func (m *Manager) WriteUnit(ctx context.Context, u UnitSpec) error {
	content, err := RenderUnit(u)
	if err != nil {
		return err
	}
	unit, _ := unitName(u.Name)
	spec := safefile.Spec{
		Path:    m.unitPath(unit),
		Content: content,
		Perm:    UnitPerm,
		Verify:  func(ctx context.Context) error { return m.verifyLoaded(ctx, unit) },
	}
	if err := m.applier().Apply(ctx, spec); err != nil {
		if rerr := m.DaemonReload(context.WithoutCancel(ctx)); rerr != nil {
			m.logger().Warn("换回服务文件后重新读取失败", "unit", unit, "error", rerr.Error())
		}
		return err
	}
	return nil
}

// verifyLoaded 让 systemd 重新读取服务文件，并确认新文件能被正常读取（LoadState=loaded）。
func (m *Manager) verifyLoaded(ctx context.Context, unit string) error {
	if err := m.DaemonReload(ctx); err != nil {
		return err
	}
	props, err := m.show(ctx, unit, "LoadState")
	if err != nil {
		return err
	}
	if v := props["LoadState"]; v != "loaded" {
		return errs.New(errs.SvcInvalidUnit, "系统没能读取新的服务文件 "+unit+"，已换回原来的文件", "").WithDetail("LoadState=" + v)
	}
	return nil
}

// RemoveUnit 卸载服务：停止 → 取消自启 → 删除服务文件（连同 safefile 留下的备份）→ daemon-reload。
// 系统里已经没有这个服务时跳过停止和取消自启（这两步对不存在的服务会报错），只清理文件，
// 这样卸载做到一半失败后可以放心重试。
func (m *Manager) RemoveUnit(ctx context.Context, name string) error {
	st, err := m.Status(ctx, name)
	if err != nil {
		return err
	}
	if st.Exists {
		if err := m.Stop(ctx, st.Name); err != nil {
			return err
		}
		if err := m.Disable(ctx, st.Name); err != nil {
			return err
		}
	}
	p := m.unitPath(st.Name)
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errs.Wrap(err, errs.SvcActionFailed, "删除服务文件 "+st.Name+" 失败", "请把日志发给我")
	}
	// 备份只是改文件时留的后路，服务都卸载了就没有用了；删不掉不影响卸载结果，只写日志。
	if err := os.Remove(p + safefile.BackupSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.logger().Warn("删除服务文件备份失败", "unit", st.Name, "error", err.Error())
	}
	return m.DaemonReload(ctx)
}

// unitPath 返回服务文件的完整路径。
func (m *Manager) unitPath(unit string) string {
	return filepath.Join(m.Paths.SystemdUnitDir, unit)
}
