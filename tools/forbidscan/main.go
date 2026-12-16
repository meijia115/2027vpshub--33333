// forbidscan 是自动检查第 5 项用的禁用写法扫描工具。
//
// 它用标准库 go/ast 解析代码，只看真正的代码，注释不会被误报。检查四类写法：
// 把 shell 程序和 -c 参数连起来执行整句命令（宪法第 26 条）；在 internal/core/execx 以外导入 os/exec；
// 在允许名单以外直接用 os.WriteFile、ioutil.WriteFile 写文件（改配置只能经过 internal/core/safefile，宪法第 15 条）；
// 在 internal/fetch 以外使用 http.Get、http.Head、http.Post、http.PostForm、http.DefaultClient
// 这些没有超时的默认客户端（03 号第三节第 5 条）。
//
// 豁免规则：_test.go 测试文件不检查 shell 字符串、写文件和 http，因为测试本来就要写临时文件、连本地假服务器，
// 测试字符串也容易误报；但测试文件仍然禁止导入 os/exec（测试不允许真的执行系统命令）。
// tools/ 下是只在 GitHub 上运行的检查程序，不会装到 VPS 上，所以允许写文件，其他规则照常检查。
// testdata 目录里放的是违规样例，整个跳过。
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// execAllowed 是允许直接导入 os/exec 的目录：执行系统命令只能经过 core/execx（03 号第三节第 1 条）。
var execAllowed = []string{"internal/core/execx"}

// writeAllowed 是允许直接写文件的目录。目前只有 core/safefile：宪法第 15 条的改配置固定步骤由它实现，
// 它内部必须自己写临时文件。其他地基包需要写文件时应调用 safefile；确需加入名单，先向总指挥申请。
var writeAllowed = []string{"internal/core/safefile"}

// httpAllowed 是允许使用默认 HTTP 客户端的目录：下载软件和名单只能经过 fetch（03 号第三节第 5 条）。
var httpAllowed = []string{"internal/fetch"}

// httpBanned 是 net/http 里会用到没有超时的默认客户端的名字。
var httpBanned = map[string]bool{"Get": true, "Head": true, "Post": true, "PostForm": true, "DefaultClient": true}

// shellNames 是会把一整句字符串当命令执行的 shell 程序名，按去掉目录后的名字比较。
var shellNames = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "ash": true}

// shellFlag 匹配 shell 的 -c 参数，也包括 -lc、-ec 这类合在一起的写法。
var shellFlag = regexp.MustCompile(`^-[A-Za-z]*c[A-Za-z]*$`)

// shellInString 匹配写在同一个字符串里的“shell 程序名 + -c 参数”。
var shellInString = regexp.MustCompile(`(?:^|[\s/])(?:sh|bash|dash|zsh|ksh|ash)\s+-[A-Za-z]*c[A-Za-z]*(?:\s|$)`)

// finding 是一处禁用写法。
type finding struct {
	file string
	line int
	msg  string
}

func main() {
	root := flag.String("root", ".", "仓库根目录")
	flag.Parse()
	os.Exit(run(*root, os.Stdout))
}

// run 执行扫描并返回退出码：0 表示没有发现禁用写法。
func run(root string, out io.Writer) int {
	found, err := scan(root)
	if err != nil {
		fmt.Fprintf(out, "禁用写法扫描失败：%v\n", err)
		return 1
	}
	if len(found) == 0 {
		fmt.Fprintln(out, "禁用写法扫描通过：没有发现整句交给 shell 执行、越界使用 os/exec、直接写配置文件或使用默认 HTTP 客户端的代码。")
		return 0
	}
	for _, f := range found {
		fmt.Fprintf(out, "发现禁用写法：%s 第 %d 行%s\n", f.file, f.line, f.msg)
	}
	fmt.Fprintf(out, "共发现 %d 处禁用写法，请按提示修改。\n", len(found))
	return 1
}

// skipDir 判断目录是否要跳过：testdata、vendor 以及以 . 或 _ 开头的目录。
func skipDir(name string) bool {
	return name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// scan 扫描 root 下全部 Go 文件，结果按文件和行号排序。
func scan(root string) ([]finding, error) {
	var found []finding
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		items, err := scanSource(fset, filepath.ToSlash(rel), src)
		if err != nil {
			return err
		}
		found = append(found, items...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].file != found[j].file {
			return found[i].file < found[j].file
		}
		return found[i].line < found[j].line
	})
	return found, nil
}

// scanSource 扫描一个 Go 文件；rel 是相对仓库根目录、用 / 分隔的路径，用来判断豁免规则。
func scanSource(fset *token.FileSet, rel string, src []byte) ([]finding, error) {
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 失败（%v）", rel, err)
	}
	dir := path.Dir(rel)
	isTest := strings.HasSuffix(rel, "_test.go")
	checkWrite := !isTest && !under(dir, "tools") && !underAny(dir, writeAllowed)
	checkHTTP := !isTest && !underAny(dir, httpAllowed)
	var found []finding
	add := func(pos token.Pos, msg string) {
		found = append(found, finding{file: rel, line: fset.Position(pos).Line, msg: msg})
	}
	// names 记录每个导入包在本文件里用的名字（考虑了别名）。
	names := map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if p == "os/exec" && !underAny(dir, execAllowed) {
			add(imp.Pos(), "直接导入了 os/exec：执行系统命令只能经过 internal/core/execx（03 号第三节第 1 条）")
		}
		local := path.Base(p)
		if imp.Name != nil {
			local = imp.Name.Name
		}
		names[p] = local
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if !isTest {
				checkShellSeq(x.Args, add)
			}
			if checkWrite && (isSelector(x.Fun, names["os"], "WriteFile") || isSelector(x.Fun, names["io/ioutil"], "WriteFile")) {
				add(x.Pos(), "直接调用了 WriteFile 写文件：改配置文件只能经过 internal/core/safefile（宪法第 15 条、03 号第三节第 2 条）")
			}
		case *ast.CompositeLit:
			if !isTest {
				checkShellSeq(x.Elts, add)
			}
		case *ast.BasicLit:
			if !isTest && x.Kind == token.STRING {
				if s, err := strconv.Unquote(x.Value); err == nil && shellInString.MatchString(s) {
					add(x.Pos(), "的字符串里写了 shell 程序加 -c 参数的整句命令：违反宪法第 26 条，请改用 execx.Run(程序名, 参数...)")
				}
			}
		case *ast.SelectorExpr:
			if checkHTTP && httpBanned[x.Sel.Name] && isSelector(x, names["net/http"], x.Sel.Name) {
				add(x.Pos(), "使用了 http."+x.Sel.Name+"：它用的是没有超时的默认客户端，下载只能经过 internal/fetch，其他外部请求请自建带超时的客户端（03 号第三节第 5 条）")
			}
		}
		return true
	})
	return found, nil
}

// checkShellSeq 检查一串参数（函数调用的参数或列表的元素）里是否先出现 shell 程序名、后出现 -c 参数。
func checkShellSeq(exprs []ast.Expr, add func(token.Pos, string)) {
	sawShell := false
	for _, e := range exprs {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			continue
		}
		if shellNames[path.Base(s)] {
			sawShell = true
			continue
		}
		if sawShell && shellFlag.MatchString(s) {
			add(lit.Pos(), "把 shell 程序和 -c 参数一起传了进去（等于把整句命令交给 shell 执行）：违反宪法第 26 条，请改用 execx.Run(程序名, 参数...)")
			return
		}
	}
}

// isSelector 判断表达式是不是“包名.名字”；pkg 为空表示本文件没有导入这个包。
func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || pkg == "" || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

// under 判断 dir 是不是 base 本身或它下面的子目录。
func under(dir, base string) bool {
	return dir == base || strings.HasPrefix(dir, base+"/")
}

// underAny 判断 dir 是否在名单里任何一个目录之下。
func underAny(dir string, bases []string) bool {
	for _, b := range bases {
		if under(dir, b) {
			return true
		}
	}
	return false
}
