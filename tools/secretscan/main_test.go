package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件里的违规样例都用字符串拼接构造（例如把关键词拆成两半），
// 这样仓库自检时扫描器读到的是被拆开的文字，不会把本测试文件当成泄露。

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

func TestScanLineFindsSecrets(t *testing.T) {
	samples := []string{
		"db_pass" + "word = \"Abcd1234efgh\"",
		"-----BEGIN " + "OPENSSH PRIVATE KEY-----",
		"tok := \"" + "gh" + "p_" + strings.Repeat("A1b2", 9) + "\"",
		"id: " + "AK" + "IA" + "ABCDEFGHIJKLMNOP",
		"\"api" + "_key\": \"" + "x9Y8w7V6u5T4" + "\"",
		"slack " + "xo" + "xb-" + "1234567890-abcdef",
		"bot " + "123456789:" + "AA" + strings.Repeat("b", 33),
		"SMTP_PASS" + "WORD='" + "Zx9-Qw3-Er7" + "'",
	}
	for i, s := range samples {
		if hits := scanLine(s); len(hits) == 0 {
			t.Errorf("第 %d 个样例应该被发现，但没有", i+1)
		}
	}
}

func TestScanLineAllowsFakesAndPlaceholders(t *testing.T) {
	samples := []string{
		"pass" + "word = \"" + fakePrefix + "abc12345\"",
		"tok" + "en: \"********\"",
		"sec" + "ret_file := \"/etc/vps-hub/master.key\"",
		"tok" + "en_key = \"settings.github_tok" + "en_enc\"",
		"pass" + "word = os.Getenv(\"X\")",
		"if pass" + "word == \"abcdefgh1\" {",
		"-----BEGIN " + "PRIVATE KEY----- " + fakePrefix + "示例",
		"// 这里只是提到 pass" + "word 这个词",
		"Pass" + "word string `json:\"pass" + "word\"`",
		"tok" + "en: \"短\"",
		"sec" + "ret: \"请在这里填写你自己的密钥\"",
		"tok" + "en = \"${{ secrets.X }}\"",
	}
	for i, s := range samples {
		if hits := scanLine(s); len(hits) != 0 {
			t.Errorf("第 %d 个样例不应该被报告，实际命中：%v", i+1, hits)
		}
	}
}

func TestIsPlaceholder(t *testing.T) {
	check := func(v string, want bool) {
		t.Helper()
		if got := isPlaceholder(v); got != want {
			t.Errorf("%q：期望 %v，实际 %v", v, want, got)
		}
	}
	check(fakePrefix+"x", true)
	check("/var/tmp/x", true)
	check("traffic.limit_gb", true)
	check("xxxxxxxx", true)
	check("%s-%d-abc", true)
	check("<your-key>", true)
	check("Abcd1234efgh", false)
	check("", false)
}

func TestScanTestdata(t *testing.T) {
	found, err := scan("testdata")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 0 {
		t.Fatalf("testdata 里只有 FAKE_SECRET_ 开头的假秘密，应该全部放行，实际：%+v", found)
	}
}

func TestRun(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "ok.txt", "没有秘密\n")
	var out bytes.Buffer
	if code := run(root, &out); code != 0 {
		t.Fatalf("没有秘密时应该通过，输出：\n%s", out.String())
	}
	secretLine := "pass" + "word = \"" + "Qw3rty-Zx9!" + "\"\n"
	writeFile(t, root, "config/app.conf", "# 示例\n"+secretLine)
	writeFile(t, root, ".git/config", secretLine)
	writeFile(t, root, "bin/blob", "\x00"+secretLine)
	out.Reset()
	if code := run(root, &out); code != 1 {
		t.Fatalf("有疑似秘密时应该不通过，输出：\n%s", out.String())
	}
	text := out.String()
	if !strings.Contains(text, "发现疑似秘密：config/app.conf 第 2 行") {
		t.Errorf("输出里应该写明文件和行号，实际：\n%s", text)
	}
	if strings.Contains(text, ".git") || strings.Contains(text, "bin/blob") {
		t.Errorf(".git 目录和二进制文件应该跳过，实际：\n%s", text)
	}
	if strings.Contains(text, "Qw3rty") {
		t.Errorf("输出里不应该出现疑似秘密本身")
	}
	out.Reset()
	if code := run(filepath.Join(root, "missing"), &out); code != 1 {
		t.Fatalf("目录不存在时应该失败")
	}
}
