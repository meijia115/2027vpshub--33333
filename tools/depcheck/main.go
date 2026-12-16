// depcheck 是自动检查第 4 项用的依赖规则检查工具（需求 F1-42）。
//
// 它只用标准库 go/parser 读取 internal/ 和 cmd/ 下每个 Go 文件（含测试文件）的导入，按 01 号第五节检查：
// cmd → api、cli → modules/* → edge、firewall、fetch、auth → manifest → core/*，只能向下导入，
// 跨层向下（例如 modules 直接用 core）是允许的；业务模块之间不能互相导入；core 不能导入 core 以外的项目包。
//
// 文档没写清楚的两处先按“禁止”处理，并已写进交付单的疑问：公共设施层（edge、firewall、fetch、auth）之间
// 互相导入，以及 api 和 cli 之间互相导入。core 内部子包之间互相导入暂时允许，循环导入 Go 本身就会报错。
// 不在 01 号第二节目录树里的目录或项目包，也按不通过处理。
package main

import (
	"errors"
	"flag"
	"fmt"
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

// 各层从下往上编号，数字大的可以导入数字小的。
const (
	layerCore = iota
	layerManifest
	layerFacility
	layerModules
	layerFacade
	layerCmd
)

// unit 是导入关系里的一个单位：所在的层和所在的组，同一组内的包可以互相导入。
type unit struct {
	layer int
	group string
}

// violation 是一条违反依赖规则的导入。
type violation struct {
	file   string
	line   int
	target string
	reason string
}

func main() {
	root := flag.String("root", ".", "仓库根目录")
	flag.Parse()
	os.Exit(run(*root, os.Stdout))
}

// run 执行检查并返回退出码：0 表示没有违规。
func run(root string, out io.Writer) int {
	violations, err := scan(root)
	if err != nil {
		fmt.Fprintf(out, "依赖规则检查失败：%v\n", err)
		return 1
	}
	if len(violations) == 0 {
		fmt.Fprintln(out, "依赖规则检查通过：internal/ 和 cmd/ 下没有违反 01 号第五节的导入。")
		return 0
	}
	for _, v := range violations {
		fmt.Fprintf(out, "依赖规则不通过：%s 第 %d 行导入了 %s —— %s\n", v.file, v.line, v.target, v.reason)
	}
	fmt.Fprintf(out, "共发现 %d 处违反依赖规则的导入，请按 01 号第五节调整调用方向。\n", len(violations))
	return 1
}

// layerName 返回层的中文名称。
func layerName(layer int) string {
	switch layer {
	case layerCore:
		return "地基层 core"
	case layerManifest:
		return "定稿清单 manifest"
	case layerFacility:
		return "公共设施层（edge、firewall、fetch、auth）"
	case layerModules:
		return "业务层 modules"
	case layerFacade:
		return "门面层（api、cli）"
	default:
		return "程序入口 cmd"
	}
}

// classify 根据相对仓库根目录的路径判断包属于哪一层；不在 01 号第二节目录树里的返回 false。
func classify(rel string) (unit, bool) {
	parts := strings.Split(rel, "/")
	if len(parts) >= 2 && parts[0] == "cmd" {
		return unit{layerCmd, "cmd/" + parts[1]}, true
	}
	if len(parts) < 2 || parts[0] != "internal" {
		return unit{}, false
	}
	switch name := parts[1]; {
	case name == "core" && len(parts) >= 3:
		return unit{layerCore, "core"}, true
	case name == "manifest":
		return unit{layerManifest, name}, true
	case name == "edge" || name == "firewall" || name == "fetch" || name == "auth":
		return unit{layerFacility, name}, true
	case name == "modules" && len(parts) >= 3:
		return unit{layerModules, "modules/" + parts[2]}, true
	case name == "api" || name == "cli":
		return unit{layerFacade, name}, true
	}
	return unit{}, false
}

// checkImport 判断 from 导入 to 是否允许，不允许时返回中文原因。
func checkImport(from, to unit) string {
	switch {
	case from.group == to.group, from.layer > to.layer:
		return ""
	case from.layer < to.layer:
		return fmt.Sprintf("下层不能调用上层：%s 不能导入 %s", layerName(from.layer), layerName(to.layer))
	case from.layer == layerModules:
		return "业务模块之间不能直接调用，请改走 01 号第四节的登记接口或 core/events 事件钩子"
	case from.layer == layerFacility:
		return "公共设施层之间互相导入：01 号文档没写明是否允许，暂按禁止处理（已写进交付单的疑问）"
	case from.layer == layerFacade:
		return "api 和 cli 之间互相导入：01 号文档没写明是否允许，暂按禁止处理（已写进交付单的疑问）"
	default:
		return "同一层的不同包之间不能互相导入"
	}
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

// skipDir 判断目录是否要跳过：testdata 以及以 . 或 _ 开头的目录，Go 工具本身也会忽略它们。
func skipDir(name string) bool {
	return name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// scan 检查 root 下 internal/ 和 cmd/ 里全部 Go 文件的导入，结果按文件和行号排序。
func scan(root string) ([]violation, error) {
	modPath, err := readModulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	var found []violation
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		base := filepath.Join(root, top)
		if _, statErr := os.Stat(base); errors.Is(statErr, fs.ErrNotExist) {
			continue
		}
		walkErr := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p != base && skipDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") {
				return nil
			}
			vs, err := checkFile(fset, root, p, modPath)
			if err != nil {
				return err
			}
			found = append(found, vs...)
			return nil
		})
		if walkErr != nil {
			return nil, walkErr
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].file != found[j].file {
			return found[i].file < found[j].file
		}
		return found[i].line < found[j].line
	})
	return found, nil
}

// checkFile 检查一个文件里的全部项目内导入。
func checkFile(fset *token.FileSet, root, p, modPath string) ([]violation, error) {
	relFile, err := filepath.Rel(root, p)
	if err != nil {
		return nil, err
	}
	relFile = filepath.ToSlash(relFile)
	f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 失败（%v）", relFile, err)
	}
	from, ok := classify(path.Dir(relFile))
	if !ok {
		return []violation{{file: relFile, line: 1, target: "（无）", reason: "这个文件所在的目录不在 01 号第二节的目录树里，新增目录请先向总指挥申请"}}, nil
	}
	var found []violation
	for _, imp := range f.Imports {
		target, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("%s 里有无法识别的导入路径 %s", relFile, imp.Path.Value)
		}
		if target != modPath && !strings.HasPrefix(target, modPath+"/") {
			continue
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(target, modPath), "/")
		line := fset.Position(imp.Pos()).Line
		to, ok := classify(rel)
		if !ok {
			found = append(found, violation{file: relFile, line: line, target: rel, reason: "导入了不在 01 号架构里的项目包"})
			continue
		}
		if reason := checkImport(from, to); reason != "" {
			found = append(found, violation{file: relFile, line: line, target: rel, reason: reason})
		}
	}
	return found, nil
}
