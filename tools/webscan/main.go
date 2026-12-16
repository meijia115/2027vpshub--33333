// webscan 是自动检查第 9 项用的网页外部资源检查工具（03 号第一节、需求 F5-15）。
//
// 它扫描 web/ 下的 html、css、js 文件：凡是引号、括号、等号后面紧跟 http://、https:// 或 // 开头的地址，
// 都算引用了外部网站的资源，检查不通过。网页用到的脚本、样式、字体、图片必须全部打包进面板程序。
// 唯一的例外是 SVG、XML 的命名空间地址（http://www.w3.org/ 开头），它只是一个名字，浏览器不会去下载。
// web/ 目录还不存在，或者里面还没有网页文件时，本项检查跳过并打印说明。
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// webExts 是要检查的网页文件类型。
var webExts = map[string]bool{".html": true, ".htm": true, ".css": true, ".js": true, ".mjs": true}

// externalRef 匹配引号、括号、等号后面紧跟的外部地址，第 1 组是地址本身。
var externalRef = regexp.MustCompile("[\"'`(=]\\s*((?i:https?:)?//[^\\s\"'`()<>]+)")

// namespacePrefix 是允许出现的命名空间地址前缀。
const namespacePrefix = "http://www.w3.org/"

// finding 是一处外部资源引用。
type finding struct {
	file string
	line int
	url  string
}

func main() {
	root := flag.String("root", ".", "仓库根目录")
	flag.Parse()
	os.Exit(run(*root, os.Stdout))
}

// run 执行检查并返回退出码：0 表示通过或跳过。
func run(root string, out io.Writer) int {
	webDir := filepath.Join(root, "web")
	info, err := os.Stat(webDir)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(out, "web/ 目录还不存在（网页界面还没开始写），本项检查跳过。")
		return 0
	}
	if err != nil {
		fmt.Fprintf(out, "网页外部资源检查失败：%v\n", err)
		return 1
	}
	if !info.IsDir() {
		fmt.Fprintln(out, "网页外部资源检查失败：web 应该是一个目录，但它是一个文件。")
		return 1
	}
	found, count, err := scan(root, webDir)
	if err != nil {
		fmt.Fprintf(out, "网页外部资源检查失败：%v\n", err)
		return 1
	}
	if count == 0 {
		fmt.Fprintln(out, "web/ 下还没有 html、css、js 文件，本项检查跳过。")
		return 0
	}
	if len(found) == 0 {
		fmt.Fprintf(out, "网页外部资源检查通过：检查了 %d 个网页文件，没有引用外部网站的资源。\n", count)
		return 0
	}
	for _, f := range found {
		fmt.Fprintf(out, "发现外部资源引用：%s 第 %d 行引用了 %s，网页只能使用打包在面板程序里的资源\n", f.file, f.line, f.url)
	}
	fmt.Fprintf(out, "共发现 %d 处外部资源引用，请把用到的文件放进 web/ 并改用面板内部的地址。\n", len(found))
	return 1
}

// scan 扫描 web/ 下的网页文件，返回发现的外部引用和检查过的文件数。
func scan(root, webDir string) ([]finding, int, error) {
	var found []finding
	count := 0
	err := filepath.WalkDir(webDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !webExts[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		count++
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		for _, item := range scanText(string(data)) {
			item.file = filepath.ToSlash(rel)
			found = append(found, item)
		}
		return nil
	})
	return found, count, err
}

// scanText 找出一段网页源码里的外部地址；返回值里的 file 字段由调用方填写。
func scanText(text string) []finding {
	var found []finding
	for i, line := range strings.Split(text, "\n") {
		for _, m := range externalRef.FindAllStringSubmatch(line, -1) {
			if strings.HasPrefix(m[1], namespacePrefix) {
				continue
			}
			found = append(found, finding{line: i + 1, url: m[1]})
		}
	}
	return found
}
