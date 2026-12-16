// covercheck 是自动检查第 2 项用的覆盖率门槛检查工具。
//
// 它读取 go test -coverprofile 生成的覆盖率文件，按 03 号第五节的门槛逐个包核对：
// 地基层（internal/core/*、manifest、fetch、edge、firewall、auth）不低于 80%，
// 业务层（internal/modules/*）不低于 60%；其他目录（cmd、api、cli、tools）03 号没有规定门槛，只显示不判定。
//
// 还没有可执行语句的包（目前只有 doc.go 说明文件）暂时跳过门槛并打印说明。
// 这样的包在覆盖率文件里可能完全不出现，所以本工具会自己解析 internal/ 下的源码，
// 区分“确实还没有代码”和“有代码却没被统计到”两种情况，后者按不通过处理。
package main

import (
	"errors"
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
	"sort"
	"strconv"
	"strings"
)

// foundationMin 是地基层的覆盖率门槛（百分比）。
const foundationMin = 80.0

// businessMin 是业务层的覆盖率门槛（百分比）。
const businessMin = 60.0

// block 是覆盖率文件里的一段代码：语句数和是否被执行过。
type block struct {
	stmts   int
	covered bool
}

// coverage 是一个包的语句总数和被执行过的语句数。
type coverage struct {
	total   int
	covered int
}

// result 是一个包的检查结论。
type result struct {
	message string
	failed  bool
}

func main() {
	profile := flag.String("profile", "coverage.out", "go test -coverprofile 生成的覆盖率文件")
	root := flag.String("root", ".", "仓库根目录")
	flag.Parse()
	os.Exit(run(*profile, *root, os.Stdout))
}

// run 执行整套检查并返回退出码：0 表示全部达标。
func run(profilePath, root string, out io.Writer) int {
	modPath, err := readModulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		fmt.Fprintf(out, "覆盖率检查失败：%v\n", err)
		return 1
	}
	data, err := os.ReadFile(profilePath)
	if err != nil {
		fmt.Fprintf(out, "覆盖率检查失败：打不开覆盖率文件 %s（%v），请确认上一步 go test 已经生成了它\n", profilePath, err)
		return 1
	}
	covers, err := parseProfile(string(data))
	if err != nil {
		fmt.Fprintf(out, "覆盖率检查失败：%v\n", err)
		return 1
	}
	codePkgs, err := findCodePackages(root)
	if err != nil {
		fmt.Fprintf(out, "覆盖率检查失败：%v\n", err)
		return 1
	}
	failed := 0
	for _, r := range evaluate(modPath, covers, codePkgs) {
		fmt.Fprintln(out, r.message)
		if r.failed {
			failed++
		}
	}
	if failed > 0 {
		fmt.Fprintf(out, "覆盖率检查没通过：有 %d 个包不达标，请给这些包补充测试。\n", failed)
		return 1
	}
	fmt.Fprintln(out, "覆盖率检查通过。")
	return 0
}

// readModulePath 从 go.mod 里读出模块路径（module 那一行）。
func readModulePath(goMod string) (string, error) {
	data, err := os.ReadFile(goMod)
	if err != nil {
		return "", fmt.Errorf("读不到 go.mod（%v）", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`), nil
		}
	}
	return "", errors.New("go.mod 里没有 module 这一行")
}

// parseProfile 解析覆盖率文件，按包汇总语句数，键是包的导入路径。
// 同一段代码可能出现多次（多个测试程序都统计到它），只要有一次执行过就算覆盖。
func parseProfile(text string) (map[string]*coverage, error) {
	blocks := map[string]block{}
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		key, stmts, count, err := parseLine(line)
		if err != nil {
			return nil, fmt.Errorf("覆盖率文件第 %d 行格式不对（%v）", i+1, err)
		}
		b := blocks[key]
		b.stmts = stmts
		if count > 0 {
			b.covered = true
		}
		blocks[key] = b
	}
	pkgs := map[string]*coverage{}
	for key, b := range blocks {
		pkg := path.Dir(key[:strings.LastIndex(key, ":")])
		c := pkgs[pkg]
		if c == nil {
			c = &coverage{}
			pkgs[pkg] = c
		}
		c.total += b.stmts
		if b.covered {
			c.covered += b.stmts
		}
	}
	return pkgs, nil
}

// parseLine 解析覆盖率文件的一行，格式是“文件:起始行.列,结束行.列 语句数 执行次数”。
func parseLine(line string) (string, int, int, error) {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return "", 0, 0, errors.New("应该是用空格分开的 3 段")
	}
	if !strings.Contains(fields[0], ":") {
		return "", 0, 0, errors.New("缺少文件名和行号之间的冒号")
	}
	stmts, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", 0, 0, fmt.Errorf("语句数不是数字：%s", fields[1])
	}
	count, err := strconv.Atoi(fields[2])
	if err != nil {
		return "", 0, 0, fmt.Errorf("执行次数不是数字：%s", fields[2])
	}
	return fields[0], stmts, count, nil
}

// findCodePackages 找出 internal/ 下所有 Go 包，并判断每个包是否已经有可执行语句。
// 返回值的键是相对仓库根目录的路径（例如 internal/core/config），值为 true 表示有可执行语句。
func findCodePackages(root string) (map[string]bool, error) {
	pkgs := map[string]bool{}
	base := filepath.Join(root, "internal")
	if _, err := os.Stat(base); errors.Is(err, fs.ErrNotExist) {
		return pkgs, nil
	}
	fset := token.NewFileSet()
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != base && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(p))
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("解析 %s 失败（%v）", filepath.ToSlash(p), err)
		}
		pkgs[rel] = pkgs[rel] || hasStatements(f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pkgs, nil
}

// skipDir 判断目录是否要跳过：testdata 以及以 . 或 _ 开头的目录，Go 工具本身也会忽略它们。
func skipDir(name string) bool {
	return name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// hasStatements 判断文件里有没有覆盖率工具会统计的语句（函数体或匿名函数体里的语句）。
func hasStatements(f *ast.File) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Body != nil && len(x.Body.List) > 0 {
				found = true
			}
		case *ast.FuncLit:
			if len(x.Body.List) > 0 {
				found = true
			}
		}
		return !found
	})
	return found
}

// relPath 把包的导入路径换成相对仓库根目录的路径。
func relPath(modPath, pkg string) string {
	if pkg == modPath {
		return "."
	}
	return strings.TrimPrefix(pkg, modPath+"/")
}

// evaluate 对每个包给出结论，按路径排序。
func evaluate(modPath string, covers map[string]*coverage, codePkgs map[string]bool) []result {
	byRel := map[string]*coverage{}
	for pkg, c := range covers {
		byRel[relPath(modPath, pkg)] = c
	}
	names := []string{}
	for rel := range codePkgs {
		names = append(names, rel)
	}
	for rel := range byRel {
		if _, ok := codePkgs[rel]; !ok {
			names = append(names, rel)
		}
	}
	sort.Strings(names)
	results := make([]result, 0, len(names))
	for _, rel := range names {
		results = append(results, judge(rel, byRel[rel], codePkgs[rel]))
	}
	return results
}

// judge 按门槛给出一个包的结论。
func judge(rel string, c *coverage, hasCode bool) result {
	limit, layer := thresholdFor(rel)
	if c == nil || c.total == 0 {
		switch {
		case limit == 0:
			return result{message: fmt.Sprintf("［不设门槛］%s：没有可执行语句", rel)}
		case hasCode:
			return result{message: fmt.Sprintf("［不通过］%s：已经有可执行代码，但覆盖率报告里统计不到它，请给它写测试", rel), failed: true}
		default:
			return result{message: fmt.Sprintf("［跳过］%s：目前只有说明文件（doc.go），没有可执行语句，暂不设门槛（%s门槛 %.0f%%，有代码后自动生效）", rel, layer, limit)}
		}
	}
	pct := float64(c.covered) * 100 / float64(c.total)
	switch {
	case limit == 0:
		return result{message: fmt.Sprintf("［不设门槛］%s：覆盖率 %.1f%%（03 号没有规定这个目录的门槛，只显示供参考）", rel, pct)}
	case pct+1e-9 < limit:
		return result{message: fmt.Sprintf("［不通过］%s：覆盖率 %.1f%%，低于%s门槛 %.0f%%，请补充测试", rel, pct, layer, limit), failed: true}
	default:
		return result{message: fmt.Sprintf("［达标］%s：覆盖率 %.1f%%（%s门槛 %.0f%%）", rel, pct, layer, limit)}
	}
}

// thresholdFor 返回目录对应的门槛和层名；返回 0 表示 03 号没有规定门槛。
func thresholdFor(rel string) (float64, string) {
	for _, dir := range []string{"internal/core", "internal/manifest", "internal/fetch", "internal/edge", "internal/firewall", "internal/auth"} {
		if under(rel, dir) {
			return foundationMin, "地基层"
		}
	}
	if strings.HasPrefix(rel, "internal/modules/") {
		return businessMin, "业务层"
	}
	return 0, ""
}

// under 判断 rel 是不是 dir 本身或它下面的子目录。
func under(rel, dir string) bool {
	return rel == dir || strings.HasPrefix(rel, dir+"/")
}
