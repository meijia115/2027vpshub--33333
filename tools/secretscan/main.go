// secretscan 是自动检查第 6 项用的秘密扫描工具。
//
// 它逐行扫描仓库里的全部文本文件（跳过 .git 目录、二进制文件和超大文件），找三类疑似秘密：
// 私钥文件开头；常见令牌格式（GitHub、AWS、Slack、Google、Telegram、Stripe）；
// 给名字里带 password、secret、token、api_key 等字样的变量或字段赋一个引号括起来的字符串值。
// 发现后只报告文件、行号和规则名，不把疑似秘密本身打印出来，免得把它再写进 GitHub 的运行日志（宪法第 23 条）。
//
// 测试数据里的假秘密统一用 FAKE_SECRET_ 开头：赋值的值以它开头时放行；令牌和私钥开头所在的那一行
// 只要带有 FAKE_SECRET_ 也放行。路径、模板、格式串、设置项键名、全是同一个字符的占位符（例如 ********）
// 不算秘密。本工具和它的测试里的违规样例都用字符串拼接或 -{5} 这类写法构造，所以仓库自检时不会扫到自己。
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// fakePrefix 是测试用假秘密的固定前缀。
const fakePrefix = "FAKE_SECRET_"

// maxFileSize 以上的文件不扫描：仓库里不应该有这么大的文本文件，大文件多半是编译产物。
const maxFileSize = 5 << 20

// rule 是一种令牌格式。
type rule struct {
	name string
	re   *regexp.Regexp
}

// tokenRules 是常见的私钥和令牌格式。
var tokenRules = []rule{
	{"私钥文件开头", regexp.MustCompile(`-{5}BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-{5}`)},
	{"GitHub 令牌", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`)},
	{"GitHub 细粒度令牌", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{40,}`)},
	{"AWS 访问密钥", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"Slack 令牌", regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
	{"Google API 密钥", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
	{"Telegram 机器人令牌", regexp.MustCompile(`\b[0-9]{8,10}:AA[0-9A-Za-z_-]{33}`)},
	{"Stripe 密钥", regexp.MustCompile(`\b[rs]k_live_[0-9A-Za-z]{20,}`)},
}

// assignRe 匹配“名字 + 赋值符号（:=、=、:）+ 引号括起来的值”，第 1 组是名字，第 2 组是值。
// 值只认 8 个以上不含空白和引号的可见英文字符，中文提示语之类的不会误报。
var assignRe = regexp.MustCompile("(?i)([a-z0-9_]*(?:passw(?:or)?d|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key)[a-z0-9_]*)[\"']?\\s*(?::=|=|:)\\s*[\"'`]([!#-&(-_a-~]{8,})[\"'`]")

// settingKey 匹配设置项键名、文件名这类“小写单词.小写单词”的值，它们不是秘密。
var settingKey = regexp.MustCompile(`^[a-z0-9_-]+(?:\.[a-z0-9_-]+)+$`)

// finding 是一处疑似秘密。
type finding struct {
	file string
	line int
	rule string
}

func main() {
	root := flag.String("root", ".", "仓库根目录")
	flag.Parse()
	os.Exit(run(*root, os.Stdout))
}

// run 执行扫描并返回退出码：0 表示没有发现疑似秘密。
func run(root string, out io.Writer) int {
	found, err := scan(root)
	if err != nil {
		fmt.Fprintf(out, "秘密扫描失败：%v\n", err)
		return 1
	}
	if len(found) == 0 {
		fmt.Fprintln(out, "秘密扫描通过：没有发现像密码、密钥、令牌的字符串。")
		return 0
	}
	for _, f := range found {
		fmt.Fprintf(out, "发现疑似秘密：%s 第 %d 行（%s）\n", f.file, f.line, f.rule)
	}
	fmt.Fprintf(out, "共发现 %d 处疑似秘密。真实秘密请立即删除并更换；测试用的假数据请改成以 %s 开头。\n", len(found), fakePrefix)
	return 1
}

// scan 扫描 root 下的全部普通文件（跳过 .git 目录和软链接），按路径顺序返回结果。
func scan(root string) ([]finding, error) {
	var found []finding
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		items, err := scanFile(root, p)
		if err != nil {
			return err
		}
		found = append(found, items...)
		return nil
	})
	return found, err
}

// scanFile 扫描一个文件；二进制文件和超大文件直接跳过。
func scanFile(root, p string) ([]finding, error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxFileSize {
		return nil, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, nil
	}
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	var found []finding
	for i, line := range strings.Split(string(data), "\n") {
		for _, name := range scanLine(line) {
			found = append(found, finding{file: rel, line: i + 1, rule: name})
		}
	}
	return found, nil
}

// scanLine 检查一行文字，返回命中的规则名称。
func scanLine(line string) []string {
	var hits []string
	if !strings.Contains(line, fakePrefix) {
		for _, r := range tokenRules {
			if r.re.MatchString(line) {
				hits = append(hits, r.name)
			}
		}
	}
	for _, m := range assignRe.FindAllStringSubmatch(line, -1) {
		if !isPlaceholder(m[2]) {
			hits = append(hits, "给 "+m[1]+" 赋了像秘密的字符串")
		}
	}
	return hits
}

// isPlaceholder 判断赋值里的值是不是假秘密或明显的占位内容。
func isPlaceholder(v string) bool {
	switch {
	case strings.HasPrefix(v, fakePrefix), strings.HasPrefix(v, "/"), settingKey.MatchString(v):
		return true
	case strings.Contains(v, "${"), strings.Contains(v, "{{"), strings.Contains(v, "%"), strings.Contains(v, "<"):
		return true
	}
	return v != "" && strings.Count(v, v[:1]) == len(v)
}
