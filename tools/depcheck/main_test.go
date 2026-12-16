package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	check := func(rel string, layer int, ok bool) {
		t.Helper()
		u, got := classify(rel)
		if got != ok || (ok && u.layer != layer) {
			t.Errorf("%s：期望 层=%d 有效=%v，实际 层=%d 有效=%v", rel, layer, ok, u.layer, got)
		}
	}
	check("cmd/vps-hub", layerCmd, true)
	check("internal/api", layerFacade, true)
	check("internal/cli/menu", layerFacade, true)
	check("internal/modules/sites", layerModules, true)
	check("internal/modules/sites/certs", layerModules, true)
	check("internal/edge", layerFacility, true)
	check("internal/firewall", layerFacility, true)
	check("internal/fetch", layerFacility, true)
	check("internal/auth", layerFacility, true)
	check("internal/manifest", layerManifest, true)
	check("internal/core/config", layerCore, true)
	check("internal/core", 0, false)
	check("internal/modules", 0, false)
	check("internal/unknown", 0, false)
	check("internal", 0, false)
	check("tools/depcheck", 0, false)
	check("cmd", 0, false)
	check("", 0, false)
}

func TestCheckImport(t *testing.T) {
	config := unit{layerCore, "core"}
	store := unit{layerCore, "core"}
	manifest := unit{layerManifest, "manifest"}
	edge := unit{layerFacility, "edge"}
	firewall := unit{layerFacility, "firewall"}
	sites := unit{layerModules, "modules/sites"}
	nodes := unit{layerModules, "modules/nodes"}
	api := unit{layerFacade, "api"}
	cli := unit{layerFacade, "cli"}
	cmd := unit{layerCmd, "cmd/vps-hub"}
	check := func(name string, from, to unit, allowed bool) {
		t.Helper()
		if got := checkImport(from, to) == ""; got != allowed {
			t.Errorf("%s：期望允许=%v，实际允许=%v（原因：%s）", name, allowed, got, checkImport(from, to))
		}
	}
	check("core 内部子包互相导入", config, store, true)
	check("manifest 导入 core", manifest, config, true)
	check("edge 导入 manifest", edge, manifest, true)
	check("modules 跨层导入 core", sites, config, true)
	check("api 导入 modules", api, sites, true)
	check("cli 导入 firewall", cli, firewall, true)
	check("cmd 导入 api", cmd, api, true)
	check("cmd 导入 core", cmd, config, true)
	check("同一个业务模块内部", sites, sites, true)
	check("core 导入 manifest", config, manifest, false)
	check("manifest 导入 edge", manifest, edge, false)
	check("firewall 导入 api", firewall, api, false)
	check("modules 导入 cli", sites, cli, false)
	check("业务模块互相导入", sites, nodes, false)
	check("公共设施层互相导入", edge, firewall, false)
	check("api 导入 cli", api, cli, false)
	check("api 导入 cmd", api, cmd, false)
	check("不同 cmd 互相导入", cmd, unit{layerCmd, "cmd/other"}, false)
}

// describe 把违规列表整理成“文件 -> 目标”的有序文字，方便和期望结果比较。
func describe(vs []violation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, fmt.Sprintf("%s -> %s", v.file, v.target))
	}
	sort.Strings(out)
	return out
}

func TestScanOK(t *testing.T) {
	vs, err := scan(filepath.Join("testdata", "ok"))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 0 {
		t.Fatalf("合规样例不应该有违规，实际：%v", describe(vs))
	}
}

func TestScanBad(t *testing.T) {
	vs, err := scan(filepath.Join("testdata", "bad"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"internal/api/api.go -> internal/cli",
		"internal/core/config/config.go -> internal/manifest",
		"internal/core/store/store.go -> tools/helper",
		"internal/edge/edge.go -> internal/firewall",
		"internal/extra/extra.go -> （无）",
		"internal/firewall/firewall.go -> internal/api",
		"internal/manifest/manifest.go -> internal/fetch",
		"internal/modules/dae/dae_test.go -> internal/modules/traffic",
		"internal/modules/nodes/nodes.go -> internal/cli",
		"internal/modules/sites/sites.go -> internal/modules/nodes",
	}
	got := describe(vs)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("违规样例的检查结果不对。\n期望：\n%s\n实际：\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
	for _, v := range vs {
		if v.file == "internal/core/config/config.go" && v.line != 3 {
			t.Errorf("行号应该是 3，实际是 %d", v.line)
		}
		if v.reason == "" {
			t.Errorf("%s 的违规原因不能为空", v.file)
		}
	}
}

func TestRun(t *testing.T) {
	var out bytes.Buffer
	if code := run(filepath.Join("testdata", "ok"), &out); code != 0 {
		t.Fatalf("合规样例应该通过，输出：\n%s", out.String())
	}
	out.Reset()
	if code := run(filepath.Join("testdata", "bad"), &out); code != 1 {
		t.Fatalf("违规样例应该不通过，输出：\n%s", out.String())
	}
	if !strings.Contains(out.String(), "依赖规则不通过：internal/modules/sites/sites.go 第 3 行导入了 internal/modules/nodes") {
		t.Errorf("输出里应该写明文件、行号和导入的包，实际：\n%s", out.String())
	}
	out.Reset()
	if code := run(t.TempDir(), &out); code != 1 || !strings.Contains(out.String(), "检查失败") {
		t.Fatalf("没有 go.mod 时应该失败，输出：\n%s", out.String())
	}
}

func TestScanErrors(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("go 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := scan(root); err == nil {
		t.Error("go.mod 没有 module 行时应该报错")
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/fakehub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if vs, err := scan(root); err != nil || len(vs) != 0 {
		t.Errorf("没有 internal/ 和 cmd/ 时应该直接通过，实际：%v %v", vs, err)
	}
	dir := filepath.Join(root, "internal", "api")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.go"), []byte("package api\n\nimport (\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := scan(root); err == nil {
		t.Error("源码无法解析时应该报错")
	}
}
