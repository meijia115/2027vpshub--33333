package host

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func TestMemory(t *testing.T) {
	p, _ := newTestProbe(t)
	writeFile(t, p.Paths.MemInfo, "MemTotal:        2048000 kB\nMemFree:          100000 kB\nMemAvailable:    1024000 kB\nBuffers:            1000 kB\nSwapTotal:       1000000 kB\nSwapFree:         500000 kB\n")
	got, err := p.Memory(context.Background())
	if err != nil {
		t.Fatalf("不应出错：%v", err)
	}
	want := MemInfo{Total: 2048000 * 1024, Available: 1024000 * 1024, SwapTotal: 1000000 * 1024, SwapFree: 500000 * 1024}
	if got != want {
		t.Fatalf("结果不对：%+v", got)
	}
}

func TestMemoryNoSwapLines(t *testing.T) {
	p, _ := newTestProbe(t)
	writeFile(t, p.Paths.MemInfo, "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	got, err := p.Memory(context.Background())
	if err != nil || got.SwapTotal != 0 || got.Total != 1024000 {
		t.Fatalf("结果不对：%+v %v", got, err)
	}
}

func TestMemoryErrors(t *testing.T) {
	// 缺 MemAvailable 时不能拿 MemFree 冒充，必须算失败。
	cases := map[string]string{
		"no_available_no_memfree_fallback": "MemTotal: 1000 kB\nMemFree: 500 kB\n",
		"no_total":                         "MemAvailable: 500 kB\n",
		"not_number":                       "MemTotal: abc kB\nMemAvailable: 500 kB\n",
		"no_value":                         "MemTotal:\nMemAvailable: 500 kB\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := newTestProbe(t)
			writeFile(t, p.Paths.MemInfo, content)
			if _, err := p.Memory(context.Background()); !errs.Is(err, errs.HostReadFailed) {
				t.Fatalf("应返回 host.read_failed：%v", err)
			}
		})
	}
	p, _ := newTestProbe(t)
	if _, err := p.Memory(context.Background()); !errs.Is(err, errs.HostReadFailed) {
		t.Fatalf("文件不存在应返回 host.read_failed：%v", err)
	}
}

func TestCloud(t *testing.T) {
	cases := []struct {
		name    string
		product string
		vendor  string
		want    string
	}{
		{"gcp_product", "Google Compute Engine\n", "", CloudGCP},
		{"gcp_vendor", "", "  Google \n", CloudGCP},
		{"other", "KVM", "QEMU", CloudOther},
		{"missing", "", "", CloudOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := newTestProbe(t)
			if c.product != "" {
				writeFile(t, filepath.Join(p.Paths.DMIDir, "product_name"), c.product)
			}
			if c.vendor != "" {
				writeFile(t, filepath.Join(p.Paths.DMIDir, "sys_vendor"), c.vendor)
			}
			if got := p.Cloud(context.Background()); got != c.want {
				t.Fatalf("得到 %s，应为 %s", got, c.want)
			}
		})
	}
}
