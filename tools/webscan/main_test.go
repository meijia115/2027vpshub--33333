package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestScanTextFindsExternal(t *testing.T) {
	bad := []string{
		`<script src="https://cdn.example.com/a.js"></script>`,
		`<link rel="stylesheet" href="//fonts.example.com/x.css">`,
		`body { background: url(http://example.com/a.png); }`,
		`@import "HTTPS://example.com/b.css";`,
		`import x from 'https://example.com/m.js';`,
		"const u = `https://example.com/t`;",
		`<img src=https://example.com/i.png>`,
	}
	for _, line := range bad {
		if found := scanText(line); len(found) != 1 {
			t.Errorf("%s：应该发现 1 处外部引用，实际 %d 处", line, len(found))
		}
	}
}

func TestScanTextAllowsLocal(t *testing.T) {
	good := []string{
		`<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		`<script src="/static/app.js"></script>`,
		`<link href="./style.css">`,
		`// 这是 JS 注释`,
		`const parts = path.split("//");`,
		`background: url(data/icon.png);`,
	}
	for _, line := range good {
		if found := scanText(line); len(found) != 0 {
			t.Errorf("%s：不应该报告，实际 %v", line, found)
		}
	}
	found := scanText("第一行\n<a href=\"https://example.com/\">链接</a>\n")
	if len(found) != 1 || found[0].line != 2 || found[0].url != "https://example.com/" {
		t.Errorf("行号或地址不对：%v", found)
	}
}

func TestRun(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	if code := run(root, &out); code != 0 || !strings.Contains(out.String(), "web/ 目录还不存在") {
		t.Fatalf("没有 web/ 时应该跳过，输出：\n%s", out.String())
	}
	if err := os.Mkdir(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "web/readme.txt", "https://example.com/ 不是网页文件，不检查\n")
	out.Reset()
	if code := run(root, &out); code != 0 || !strings.Contains(out.String(), "还没有 html、css、js 文件") {
		t.Fatalf("没有网页文件时应该跳过，输出：\n%s", out.String())
	}
	writeFile(t, root, "web/index.html", "<!doctype html>\n<script src=\"/app.js\"></script>\n")
	writeFile(t, root, "web/css/site.CSS", "body { color: #333; }\n")
	out.Reset()
	if code := run(root, &out); code != 0 || !strings.Contains(out.String(), "检查了 2 个网页文件") {
		t.Fatalf("干净的网页应该通过，输出：\n%s", out.String())
	}
	writeFile(t, root, "web/index.html", "<!doctype html>\n<script src=\"https://cdn.example.com/x.js\"></script>\n")
	out.Reset()
	if code := run(root, &out); code != 1 || !strings.Contains(out.String(), "发现外部资源引用：web/index.html 第 2 行") {
		t.Fatalf("引用外部资源时应该不通过，输出：\n%s", out.String())
	}
}

func TestRunWebIsFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "web", "不是目录")
	var out bytes.Buffer
	if code := run(root, &out); code != 1 {
		t.Fatalf("web 是文件时应该失败，输出：\n%s", out.String())
	}
}
