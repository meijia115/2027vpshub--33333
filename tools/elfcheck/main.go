// elfcheck 是自动检查第 3 项用的静态链接检查工具。
//
// 它用标准库 debug/elf 打开编译出的 Linux 程序，确认两件事：没有动态加载器（程序头里没有 PT_INTERP），
// 也不依赖任何系统库（动态段里没有 DT_NEEDED）。两条都满足，说明程序是不依赖系统库的单文件，
// 拷到任何 Debian 12+、Ubuntu 24+ 的机器上都能直接运行（宪法第 4 条、03 号第一节）。
//
// 用法：go run ./tools/elfcheck 程序文件 [程序文件...]
package main

import (
	"debug/elf"
	"fmt"
	"io"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "用法：go run ./tools/elfcheck 程序文件 [程序文件...]")
		os.Exit(2)
	}
	os.Exit(run(os.Args[1:], os.Stdout))
}

// run 逐个检查程序文件并返回退出码：0 表示全部是静态链接。
func run(paths []string, out io.Writer) int {
	bad := 0
	for _, p := range paths {
		problems, err := checkFile(p)
		if err != nil {
			fmt.Fprintf(out, "静态链接检查失败：%s 不能作为 Linux 程序读取（%v）\n", p, err)
			bad++
			continue
		}
		if len(problems) == 0 {
			fmt.Fprintf(out, "%s 是静态链接程序（没有动态加载器、不依赖系统库），检查通过。\n", p)
			continue
		}
		for _, pr := range problems {
			fmt.Fprintf(out, "静态链接检查不通过：%s %s\n", p, pr)
		}
		bad++
	}
	if bad > 0 {
		fmt.Fprintln(out, "请确认编译时设置了 CGO_ENABLED=0，并且没有引入需要 C 语言系统库的组件。")
		return 1
	}
	return 0
}

// checkFile 打开一个程序文件并返回发现的问题；文件不是 ELF 格式时返回错误。
func checkFile(p string) ([]string, error) {
	f, err := elf.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var progTypes []elf.ProgType
	for _, prog := range f.Progs {
		progTypes = append(progTypes, prog.Type)
	}
	needed, err := f.DynString(elf.DT_NEEDED)
	if err != nil {
		return nil, fmt.Errorf("读取动态段失败：%w", err)
	}
	return evaluate(progTypes, needed), nil
}

// evaluate 根据程序头类型和依赖的系统库列表给出问题清单，单独拆出来方便测试。
func evaluate(progTypes []elf.ProgType, needed []string) []string {
	var problems []string
	for _, t := range progTypes {
		if t == elf.PT_INTERP {
			problems = append(problems, "带有动态加载器（PT_INTERP），说明它不是静态链接的")
			break
		}
	}
	for _, lib := range needed {
		problems = append(problems, fmt.Sprintf("依赖系统库 %s（DT_NEEDED）", lib))
	}
	return problems
}
