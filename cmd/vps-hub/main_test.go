package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestRunVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 {
		t.Fatalf("version 命令应该返回 0，实际返回 %d", code)
	}
	text := out.String()
	wants := []string{"VPS Hub 面板", "版本号：" + version, "编译时间：" + buildTime, "Go 版本：" + runtime.Version(), "定稿清单版本：" + manifestVersion}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("version 输出里缺少 %q，实际输出：\n%s", want, text)
		}
	}
	if errOut.Len() != 0 {
		t.Errorf("version 命令不应该输出错误信息，实际：%s", errOut.String())
	}
}

func TestRunNotImplemented(t *testing.T) {
	for _, args := range [][]string{nil, {"start"}, {"firewall-reset"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code == 0 {
			t.Errorf("参数 %v：尚未实现的命令不应该返回 0", args)
		}
		if !strings.Contains(errOut.String(), "尚未实现") {
			t.Errorf("参数 %v：应该提示“尚未实现”，实际：%s", args, errOut.String())
		}
		if out.Len() != 0 {
			t.Errorf("参数 %v：尚未实现的命令不应该向标准输出写内容", args)
		}
	}
}
