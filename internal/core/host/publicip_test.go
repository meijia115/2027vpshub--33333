package host

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// addrs 把文字地址换成替换用的取网卡地址函数。
func addrs(list ...string) func() ([]netip.Addr, error) {
	return func() ([]netip.Addr, error) {
		out := make([]netip.Addr, 0, len(list))
		for _, s := range list {
			out = append(out, netip.MustParseAddr(s))
		}
		return out, nil
	}
}

// gcpProbe 生成一台“在 GCP 上”的 Probe，信息服务换成本地假服务器。
func gcpProbe(t *testing.T, h http.HandlerFunc) *Probe {
	t.Helper()
	p, _ := newTestProbe(t)
	writeFile(t, filepath.Join(p.Paths.DMIDir, "product_name"), "Google Compute Engine\n")
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	p.MetadataURL = srv.URL + "/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip"
	return p
}

// metadataOK 模拟正常的信息服务：检查请求头，回应指定内容。
func metadataOK(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Metadata-Flavor", "Google")
		_, _ = w.Write([]byte(body))
	}
}

func TestPublicIPsInterface(t *testing.T) {
	p, _ := newTestProbe(t)
	p.Addrs = addrs("127.0.0.1", "10.0.0.5", "172.16.1.1", "192.168.1.1", "100.64.0.1", "169.254.1.1",
		"203.0.113.9", "192.0.2.10", "203.0.113.9", "::1", "fe80::1", "fd00::1", "2001:db8::5", "::ffff:198.51.100.7")
	got, err := p.PublicIPs(context.Background())
	if err != nil {
		t.Fatalf("不应出错：%v", err)
	}
	if !slices.Equal(got.IPv4, []string{"192.0.2.10", "198.51.100.7", "203.0.113.9"}) || !slices.Equal(got.IPv6, []string{"2001:db8::5"}) {
		t.Fatalf("地址不对：%+v", got)
	}
	if got.Source != SourceInterface || !got.Found {
		t.Fatalf("来源不对：%+v", got)
	}
}

func TestPublicIPsOnlyIPv6NotGCP(t *testing.T) {
	p, _ := newTestProbe(t)
	p.Addrs = addrs("10.0.0.5", "2001:db8::1")
	got, err := p.PublicIPs(context.Background())
	if err != nil || len(got.IPv4) != 0 || got.Source != SourceInterface || !got.Found {
		t.Fatalf("结果不对：%+v %v", got, err)
	}
}

func TestPublicIPsUnknown(t *testing.T) {
	p, _ := newTestProbe(t)
	p.Addrs = func() ([]netip.Addr, error) { return nil, errors.New("FAKE_SECRET_ 网卡读取失败") }
	got, err := p.PublicIPs(context.Background())
	if !errs.Is(err, errs.HostPublicIPUnknown) || got.Found {
		t.Fatalf("应返回 host.public_ip_unknown：%+v %v", got, err)
	}
	p.Addrs = nil
	if _, err := p.PublicIPs(context.Background()); !errs.Is(err, errs.HostPublicIPUnknown) {
		t.Fatalf("没有网卡函数也应返回 host.public_ip_unknown：%v", err)
	}
}

func TestPublicIPsGCPMetadata(t *testing.T) {
	p := gcpProbe(t, metadataOK("203.0.113.50\n"))
	p.Addrs = addrs("10.128.0.2", "2001:db8::9")
	got, err := p.PublicIPs(context.Background())
	if err != nil {
		t.Fatalf("不应出错：%v", err)
	}
	if !slices.Equal(got.IPv4, []string{"203.0.113.50"}) || got.Source != SourceGCPMetadata || len(got.IPv6) != 1 {
		t.Fatalf("结果不对：%+v", got)
	}
}

func TestPublicIPsGCPNotAskedWhenInterfaceHasIPv4(t *testing.T) {
	var asked atomic.Bool
	p := gcpProbe(t, func(w http.ResponseWriter, r *http.Request) { asked.Store(true) })
	p.Addrs = addrs("198.51.100.1")
	got, err := p.PublicIPs(context.Background())
	if err != nil || asked.Load() || got.Source != SourceInterface {
		t.Fatalf("本机有公网 IPv4 时不应询问信息服务：%+v %v %v", got, err, asked.Load())
	}
}

func TestPublicIPsGCPBadAnswers(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"wrong_header": metadataNoHeader,
		"not_ip":       metadataOK("not an ip"),
		"too_long":     metadataOK("203.0.113.50" + strings.Repeat(" ", 80)),
		"private_ip":   metadataOK("10.1.2.3"),
		"ipv6":         metadataOK("2001:db8::1"),
		"status_500":   metadataStatus,
		"redirect":     metadataRedirect,
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			p := gcpProbe(t, h)
			got, err := p.PublicIPs(context.Background())
			if !errs.Is(err, errs.HostPublicIPUnknown) || got.Found {
				t.Fatalf("应当作没查到：%+v %v", got, err)
			}
		})
	}
}

// metadataNoHeader 模拟回应头不对的服务（可能是别人冒充的）。
func metadataNoHeader(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("203.0.113.50"))
}

// metadataStatus 模拟信息服务出错。
func metadataStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Metadata-Flavor", "Google")
	w.WriteHeader(http.StatusInternalServerError)
}

// metadataRedirect 模拟跳转：客户端不应跟随，直接当作没查到。
func metadataRedirect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Metadata-Flavor", "Google")
	http.Redirect(w, r, "/elsewhere", http.StatusFound)
}
