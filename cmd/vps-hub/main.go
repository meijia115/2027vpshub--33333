// vps-hub 是 VPS Hub 面板的程序入口，vps 命令是它的短名。
//
// 目前（地基第 1 步，F1-01）只实现了 version 命令，用来确认编译时写入的版本信息；
// 其他命令都会提示“尚未实现”并以非 0 状态退出，具体功能在后续交付中实现。
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
)

// version 是面板版本号，编译时用 -ldflags "-X main.version=..." 写入（宪法第 33 条）。
var version = "开发版"

// buildTime 是编译时间（UTC），编译时用 -ldflags "-X main.buildTime=..." 写入。
// 自动检查里写入的是提交时间而不是当前时间，这样同一份代码编译两次结果一致（宪法第 32 条）。
var buildTime = "未记录"

// manifestVersion 是打包进程序的定稿清单版本，编译时用 -ldflags "-X main.manifestVersion=..." 写入。
// 定稿清单要到地基第 3 步才做，现在先保留这个变量。
var manifestVersion = "未打包"

// exitNotImplemented 是“命令尚未实现”时的退出码，和“运行成功”的 0 区分开。
const exitNotImplemented = 2

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run 按命令行参数执行命令并返回退出码；逻辑放在这里而不是 main 里，是为了能在测试中直接调用。
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "version" {
		printVersion(stdout)
		return 0
	}
	name := "vps-hub（不带参数的中文菜单）"
	if len(args) > 0 {
		name = "vps-hub " + args[0]
	}
	fmt.Fprintf(stderr, "%s 尚未实现：当前程序只是项目骨架，目前只能运行 vps-hub version 查看版本信息。\n", name)
	return exitNotImplemented
}

// printVersion 打印版本号、编译时间、Go 版本和定稿清单版本（需求 F5-25）。
func printVersion(w io.Writer) {
	fmt.Fprintln(w, "VPS Hub 面板")
	fmt.Fprintf(w, "版本号：%s\n", version)
	fmt.Fprintf(w, "编译时间：%s\n", buildTime)
	fmt.Fprintf(w, "Go 版本：%s\n", runtime.Version())
	fmt.Fprintf(w, "定稿清单版本：%s\n", manifestVersion)
}
