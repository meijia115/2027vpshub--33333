package svc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// golden 读取 testdata 里的标准答案。去掉 \r 是为了防止 Windows 上取出的副本被改成 CRLF 时误报；
// 生成内容本身一定是 LF（下面单独断言）。
func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

// xraySpec 对应 testdata/xray.service：常见的代理服务写法。
func xraySpec() UnitSpec {
	return UnitSpec{
		Name:        "xray",
		Description: "Xray 代理服务",
		ExecStart:   []string{"/usr/local/bin/xray", "run", "-config", "/usr/local/etc/xray/config.json"},
		After:       []string{"network-online.target"},
		Wants:       []string{"network-online.target"},
	}
}

// escapeSpec 对应 testdata/escape.service：覆盖全部转义规则和全部可选字段。
func escapeSpec() UnitSpec {
	return UnitSpec{
		Name:             "demo.service",
		Description:      "演示 100% 转义",
		ExecStart:        []string{"/opt/vps-hub/apps/demo/1.0/demo", `C:\dir`, `say "hi"`, "$HOME", "50%", "a b;c 'x'", ""},
		User:             "demo",
		Group:            "demo",
		WorkingDirectory: "/opt/vps-hub/data/demo",
		EnvironmentFile:  "/etc/vps-hub/demo.env",
		After:            []string{"network.target", "xray.service"},
		Type:             "exec",
	}
}

func TestRenderUnitGolden(t *testing.T) {
	for file, spec := range map[string]UnitSpec{"xray.service": xraySpec(), "escape.service": escapeSpec()} {
		got, err := RenderUnit(spec)
		if err != nil {
			t.Fatalf("%s：%v", file, err)
		}
		if bytes.Contains(got, []byte("\r")) {
			t.Fatalf("%s：生成内容不应含 CR", file)
		}
		if want := golden(t, file); !bytes.Equal(got, want) {
			t.Fatalf("%s 与标准答案不一致\n得到：\n%s\n期望：\n%s", file, got, want)
		}
	}
}

func TestQuoteArg(t *testing.T) {
	for in, want := range map[string]string{
		"":           `""`,
		"plain":      `"plain"`,
		`a\b`:        `"a\\b"`,
		`"`:          `"\""`,
		"$X ${Y}":    `"$$X $${Y}"`,
		"%n %%":      `"%%n %%%%"`,
		"空格 和;'单引号'": `"空格 和;'单引号'"`,
	} {
		if got := quoteArg(in); got != want {
			t.Fatalf("quoteArg(%q) = %s，期望 %s", in, got, want)
		}
	}
}

func TestRenderUnitInvalid(t *testing.T) {
	cases := map[string]func(*UnitSpec){
		"名称不对":           func(u *UnitSpec) { u.Name = "-x" },
		"说明为空":           func(u *UnitSpec) { u.Description = "" },
		"说明含换行":          func(u *UnitSpec) { u.Description = "a\nExecStartPre=/bin/x" },
		"说明含反斜杠":         func(u *UnitSpec) { u.Description = `a\` },
		"说明首尾空白":         func(u *UnitSpec) { u.Description = " a" },
		"没有程序":           func(u *UnitSpec) { u.ExecStart = nil },
		"程序相对路径":         func(u *UnitSpec) { u.ExecStart = []string{"xray"} },
		"程序不干净":          func(u *UnitSpec) { u.ExecStart = []string{"/usr/../bin/x"} },
		"程序含空格":          func(u *UnitSpec) { u.ExecStart = []string{"/usr/bin/a b"} },
		"程序含换行":          func(u *UnitSpec) { u.ExecStart = []string{"/usr/bin/a\n"} },
		"参数含换行":          func(u *UnitSpec) { u.ExecStart = []string{"/usr/bin/a", "x\ny"} },
		"参数含回车":          func(u *UnitSpec) { u.ExecStart = []string{"/usr/bin/a", "x\ry"} },
		"参数含行分隔符":        func(u *UnitSpec) { u.ExecStart = []string{"/usr/bin/a", "x\u2028y"} },
		"用户不对":           func(u *UnitSpec) { u.User = "root\nGroup=x" },
		"组不对":            func(u *UnitSpec) { u.Group = "-g" },
		"工作目录相对":         func(u *UnitSpec) { u.WorkingDirectory = "data" },
		"环境文件含百分号":       func(u *UnitSpec) { u.EnvironmentFile = "/etc/%n.env" },
		"After 不对":       func(u *UnitSpec) { u.After = []string{"a b"} },
		"Wants 含换行":      func(u *UnitSpec) { u.Wants = []string{"x\n"} },
		"Type 是 oneshot": func(u *UnitSpec) { u.Type = "oneshot" },
	}
	for name, mutate := range cases {
		u := escapeSpec()
		mutate(&u)
		got, err := RenderUnit(u)
		if got != nil || (!errs.Is(err, errs.SvcInvalidUnit) && !errs.Is(err, errs.SvcInvalidName)) {
			t.Fatalf("%s：应被拒绝，得到 %q %v", name, got, err)
		}
	}
}

func TestRenderUnitFixedPolicy(t *testing.T) {
	got, err := RenderUnit(xraySpec())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"StartLimitIntervalSec=0\n", "Restart=always\n", "RestartSec=3\n", "WantedBy=multi-user.target\n"} {
		if strings.Count(string(got), want) != 1 {
			t.Fatalf("应恰好包含一次 %q", want)
		}
	}
}
