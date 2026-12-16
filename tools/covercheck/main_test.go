package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testModule = "example.com/fakehub"

// writeFile 在临时目录里写一个测试用文件，目录不存在时自动创建。
func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseProfile(t *testing.T) {
	lines := []string{
		"mode: atomic",
		testModule + "/internal/core/clock/clock.go:3.20,5.2 2 1",
		testModule + "/internal/core/clock/clock.go:7.20,9.2 3 0",
		testModule + "/internal/core/clock/clock.go:7.20,9.2 3 4",
		testModule + "/internal/modules/sites/sites.go:3.20,5.2 4 0",
		"",
	}
	covers, err := parseProfile(strings.Join(lines, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	clock := covers[testModule+"/internal/core/clock"]
	if clock == nil || clock.total != 5 || clock.covered != 5 {
		t.Fatalf("clock 包统计不对：%+v", clock)
	}
	sites := covers[testModule+"/internal/modules/sites"]
	if sites == nil || sites.total != 4 || sites.covered != 0 {
		t.Fatalf("sites 包统计不对：%+v", sites)
	}
}

func TestParseProfileErrors(t *testing.T) {
	for _, line := range []string{"x.go:1.1,2.2 1", "nocolon 1 1", "x.go:1.1,2.2 a 1", "x.go:1.1,2.2 1 b"} {
		if _, err := parseProfile("mode: set\n" + line); err == nil {
			t.Errorf("格式错误的行 %q 应该报错", line)
		}
	}
}

func TestThresholdFor(t *testing.T) {
	check := func(rel string, want float64) {
		t.Helper()
		if got, _ := thresholdFor(rel); got != want {
			t.Errorf("%s 的门槛应该是 %.0f，实际是 %.0f", rel, want, got)
		}
	}
	check("internal/core/config", foundationMin)
	check("internal/manifest", foundationMin)
	check("internal/fetch", foundationMin)
	check("internal/edge/sub", foundationMin)
	check("internal/firewall", foundationMin)
	check("internal/auth", foundationMin)
	check("internal/modules/sites", businessMin)
	check("internal/api", 0)
	check("internal/cli", 0)
	check("cmd/vps-hub", 0)
	check("tools/covercheck", 0)
	check("internal/coreextra", 0)
}

func TestHasStatements(t *testing.T) {
	check := func(src string, want bool) {
		t.Helper()
		f, err := parser.ParseFile(token.NewFileSet(), "a.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := hasStatements(f); got != want {
			t.Errorf("源码 %q：期望 %v，实际 %v", src, want, got)
		}
	}
	check("// Package a 只有说明。\npackage a\n", false)
	check("package a\n\nfunc F() {}\n", false)
	check("package a\n\nconst C = 1\n", false)
	check("package a\n\nfunc F() { println() }\n", true)
	check("package a\n\nvar v = func() { println() }\n", true)
}

func TestRun(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module "+testModule+"\n\ngo 1.27\n")
	writeFile(t, root, "internal/core/config/doc.go", "// Package config 测试用。\npackage config\n")
	writeFile(t, root, "internal/core/clock/clock.go", "package clock\n\nfunc Now() int {\n\treturn 1\n}\n")
	writeFile(t, root, "internal/modules/sites/sites.go", "package sites\n\nvar f = func() int { return 2 }\n")
	writeFile(t, root, "internal/modules/sites/testdata/x.go", "package x\n\nfunc X() { println() }\n")
	lines := []string{
		"mode: atomic",
		testModule + "/internal/core/clock/clock.go:3.18,5.2 1 3",
		testModule + "/internal/modules/sites/sites.go:3.20,3.30 1 1",
		testModule + "/tools/demo/main.go:3.10,4.2 2 0",
	}
	profile := filepath.Join(root, "coverage.out")
	writeFile(t, root, "coverage.out", strings.Join(lines, "\n")+"\n")

	var out bytes.Buffer
	if code := run(profile, root, &out); code != 0 {
		t.Fatalf("应该通过，实际退出码 %d，输出：\n%s", code, out.String())
	}
	for _, want := range []string{"［跳过］internal/core/config", "［达标］internal/core/clock", "［达标］internal/modules/sites", "［不设门槛］tools/demo"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("输出里缺少 %q：\n%s", want, out.String())
		}
	}

	// 有代码却没出现在覆盖率文件里的包必须不通过。
	writeFile(t, root, "internal/modules/nodes/nodes.go", "package nodes\n\nfunc Count() int {\n\treturn 3\n}\n")
	out.Reset()
	if code := run(profile, root, &out); code == 0 || !strings.Contains(out.String(), "［不通过］internal/modules/nodes") {
		t.Fatalf("没被统计到的包应该不通过，实际退出码 %d，输出：\n%s", code, out.String())
	}
}

func TestRunLowCoverage(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module "+testModule+"\n")
	writeFile(t, root, "internal/core/clock/clock.go", "package clock\n\nfunc Now() int {\n\treturn 1\n}\n")
	lines := []string{
		"mode: set",
		testModule + "/internal/core/clock/clock.go:3.18,5.2 1 1",
		testModule + "/internal/core/clock/clock.go:6.1,9.2 4 0",
	}
	writeFile(t, root, "c.out", strings.Join(lines, "\n"))
	var out bytes.Buffer
	if code := run(filepath.Join(root, "c.out"), root, &out); code != 1 {
		t.Fatalf("覆盖率 20%% 应该不通过，实际退出码 %d，输出：\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "覆盖率 20.0%") {
		t.Errorf("输出里应该写明覆盖率 20.0%%：\n%s", out.String())
	}
}

func TestRunErrors(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	if code := run(filepath.Join(root, "c.out"), root, &out); code != 1 {
		t.Errorf("没有 go.mod 时应该失败")
	}
	writeFile(t, root, "go.mod", "go 1.27\n")
	if code := run(filepath.Join(root, "c.out"), root, &out); code != 1 {
		t.Errorf("go.mod 没有 module 行时应该失败")
	}
	writeFile(t, root, "go.mod", "module "+testModule+"\n")
	if code := run(filepath.Join(root, "c.out"), root, &out); code != 1 {
		t.Errorf("覆盖率文件不存在时应该失败")
	}
	writeFile(t, root, "c.out", "mode: set\nbad line\n")
	if code := run(filepath.Join(root, "c.out"), root, &out); code != 1 {
		t.Errorf("覆盖率文件格式错误时应该失败")
	}
	writeFile(t, root, "c.out", "mode: set\n")
	writeFile(t, root, "internal/core/clock/broken.go", "package clock\n\nfunc (\n")
	if code := run(filepath.Join(root, "c.out"), root, &out); code != 1 {
		t.Errorf("源码无法解析时应该失败")
	}
}
