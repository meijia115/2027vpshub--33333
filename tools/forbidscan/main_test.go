package main

import (
	"bytes"
	"fmt"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// scanString 扫描一段内存里的源码，rel 决定适用哪些豁免规则。
func scanString(t *testing.T, rel, src string) []finding {
	t.Helper()
	found, err := scanSource(token.NewFileSet(), rel, []byte(src))
	if err != nil {
		t.Fatalf("解析 %s 失败：%v", rel, err)
	}
	return found
}

// lines 把扫描结果整理成“文件:行号”的有序列表。
func lines(found []finding) []string {
	var out []string
	for _, f := range found {
		out = append(out, fmt.Sprintf("%s:%d", f.file, f.line))
	}
	sort.Strings(out)
	return out
}

func TestShellPatterns(t *testing.T) {
	src := "package a\n\nimport \"fmt\"\n\n// 注释里的 sh -c 不算。\nfunc f() {\n\tfmt.Println(\"sh\", \"-c\", \"ls\")\n\t_ = []string{\"/bin/bash\", \"-ec\", \"ls\"}\n\t_ = \"dash -c ls\"\n\t_ = \"shell -c 不算\"\n\t_ = []string{\"bash\", \"--version\"}\n}\n"
	got := lines(scanString(t, "internal/modules/sites/a.go", src))
	want := []string{"internal/modules/sites/a.go:7", "internal/modules/sites/a.go:8", "internal/modules/sites/a.go:9"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("期望 %v，实际 %v", want, got)
	}
	if found := scanString(t, "internal/modules/sites/a_test.go", src); len(found) != 0 {
		t.Fatalf("测试文件里的 shell 字符串应该豁免，实际：%v", lines(found))
	}
}

func TestExecImport(t *testing.T) {
	src := "package a\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"
	check := func(rel string, want int) {
		t.Helper()
		if found := scanString(t, rel, src); len(found) != want {
			t.Errorf("%s：期望 %d 处，实际 %v", rel, want, lines(found))
		}
	}
	check("internal/modules/sites/a.go", 1)
	check("internal/core/execx/run.go", 0)
	check("internal/core/execx/fake/run.go", 0)
	check("internal/core/execxtra/run.go", 1)
	check("internal/modules/sites/a_test.go", 1)
	check("tools/x/main.go", 1)
}

func TestWriteFile(t *testing.T) {
	src := "package a\n\nimport (\n\t\"io/ioutil\"\n\tfs \"os\"\n)\n\nfunc f() {\n\t_ = fs.WriteFile(\"a\", nil, 0)\n\t_ = ioutil.WriteFile(\"b\", nil, 0)\n\t_ = fs.ReadFile\n}\n"
	check := func(rel string, want int) {
		t.Helper()
		if found := scanString(t, rel, src); len(found) != want {
			t.Errorf("%s：期望 %d 处，实际 %v", rel, want, lines(found))
		}
	}
	check("internal/modules/sites/a.go", 2)
	check("internal/core/store/a.go", 2)
	check("internal/core/safefile/a.go", 0)
	check("internal/modules/sites/a_test.go", 0)
	check("tools/x/main.go", 0)
	noImport := "package a\n\ntype t struct{}\n\nfunc (t) WriteFile() {}\n\nvar os t\n\nfunc g() { os.WriteFile() }\n"
	if found := scanString(t, "internal/modules/sites/b.go", noImport); len(found) != 0 {
		t.Errorf("没有导入 os 包时不应该误报，实际：%v", lines(found))
	}
}

func TestHTTP(t *testing.T) {
	src := "package a\n\nimport web \"net/http\"\n\nfunc f() {\n\t_, _ = web.Get(\"u\")\n\t_ = web.DefaultClient\n\t_ = web.Client{}\n\t_, _ = web.NewRequest(\"GET\", \"u\", nil)\n}\n"
	check := func(rel string, want int) {
		t.Helper()
		if found := scanString(t, rel, src); len(found) != want {
			t.Errorf("%s：期望 %d 处，实际 %v", rel, want, lines(found))
		}
	}
	check("internal/modules/sites/a.go", 2)
	check("tools/x/main.go", 2)
	check("internal/fetch/a.go", 0)
	check("internal/fetch/ftp/a.go", 0)
	check("internal/modules/sites/a_test.go", 0)
}

func TestParseError(t *testing.T) {
	if _, err := scanSource(token.NewFileSet(), "internal/a/a.go", []byte("package a\n\nfunc (")); err == nil {
		t.Fatal("无法解析的源码应该报错")
	}
}

func TestScanTestdata(t *testing.T) {
	okFound, err := scan(filepath.Join("testdata", "ok"))
	if err != nil {
		t.Fatal(err)
	}
	if len(okFound) != 0 {
		t.Fatalf("合规样例不应该有发现，实际：%v", lines(okFound))
	}
	badFound, err := scan(filepath.Join("testdata", "bad"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"internal/cli/shell.go:3",
		"internal/cli/shell.go:5",
		"internal/cli/shell.go:7",
		"internal/core/config/legacy.go:6",
		"internal/modules/dae/download.go:7",
		"internal/modules/dae/download.go:9",
		"internal/modules/nodes/write.go:7",
		"internal/modules/sites/run.go:5",
		"internal/modules/sites/run.go:9",
	}
	if got := lines(badFound); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("违规样例的结果不对。\n期望：\n%s\n实际：\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

func TestRun(t *testing.T) {
	var out bytes.Buffer
	if code := run(filepath.Join("testdata", "ok"), &out); code != 0 {
		t.Fatalf("合规样例应该通过，输出：\n%s", out.String())
	}
	out.Reset()
	if code := run(filepath.Join("testdata", "bad"), &out); code != 1 {
		t.Fatalf("违规样例应该不通过，输出：\n%s", out.String())
	}
	if !strings.Contains(out.String(), "发现禁用写法：internal/modules/sites/run.go 第 9 行把 shell 程序和 -c 参数") {
		t.Errorf("输出里应该写明文件、行号和原因，实际：\n%s", out.String())
	}
	out.Reset()
	if code := run(filepath.Join(t.TempDir(), "missing"), &out); code != 1 {
		t.Fatalf("目录不存在时应该失败，输出：\n%s", out.String())
	}
}
