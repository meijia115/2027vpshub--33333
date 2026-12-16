package host

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func TestMetadataClientSettings(t *testing.T) {
	c := newMetadataClient()
	if c.Timeout != 2*time.Second {
		t.Fatalf("超时应为 2 秒：%v", c.Timeout)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("不应走代理")
	}
	if err := c.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("不应跟随跳转：%v", err)
	}
	p := New(Probe{}.Paths, nil)
	if p.MetadataURL != gcpMetadataURL || p.HTTPClient == nil || p.Addrs == nil {
		t.Fatal("New 没有填好默认值")
	}
}

func TestMetadataTimeout(t *testing.T) {
	done := make(chan struct{})
	p := gcpProbe(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-done:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(done) })
	p.HTTPClient.Timeout = 50 * time.Millisecond
	start := time.Now()
	got, err := p.PublicIPs(context.Background())
	if !errs.Is(err, errs.HostPublicIPUnknown) || got.Found {
		t.Fatalf("超时应当作没查到：%+v %v", got, err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("超时没有生效")
	}
}

func TestQueryMetadataNoClient(t *testing.T) {
	p, _ := newTestProbe(t)
	p.HTTPClient = nil
	if _, ok := p.queryMetadata(context.Background()); ok {
		t.Fatal("没有客户端时应当作没查到")
	}
	p, _ = newTestProbe(t)
	p.MetadataURL = "http://[bad"
	if _, ok := p.queryMetadata(context.Background()); ok {
		t.Fatal("地址不对时应当作没查到")
	}
	p.MetadataURL = "http://127.0.0.1:1/x"
	p.HTTPClient.Timeout = 300 * time.Millisecond
	if _, ok := p.queryMetadata(context.Background()); ok {
		t.Fatal("连不上时应当作没查到")
	}
}

func TestIsPublic(t *testing.T) {
	v4 := map[string]bool{"203.0.113.1": true, "10.0.0.1": false, "100.64.1.1": false, "169.254.169.254": false, "127.0.0.1": false, "0.1.2.3": false, "240.0.0.1": false, "255.255.255.255": false, "224.0.0.1": false, "2001:db8::1": false}
	for s, want := range v4 {
		if got := isPublic4(netip.MustParseAddr(s)); got != want {
			t.Fatalf("%s 判断为 %v，应为 %v", s, got, want)
		}
	}
	v6 := map[string]bool{"2001:db8::1": true, "::1": false, "fe80::1": false, "fd12::1": false, "ff02::1": false, "::ffff:203.0.113.1": false, "203.0.113.1": false}
	for s, want := range v6 {
		if got := isPublic6(netip.MustParseAddr(s)); got != want {
			t.Fatalf("%s 判断为 %v，应为 %v", s, got, want)
		}
	}
}

func TestInterfaceAddrs(t *testing.T) {
	// 只读本机网卡列表，不联网；这里只确认能正常返回、地址都已去掉 IPv4 映射。
	list, err := interfaceAddrs()
	if err != nil {
		t.Skipf("这台机器读不到网卡列表：%v", err)
	}
	for _, a := range list {
		if a.Is4In6() {
			t.Fatalf("地址没有去掉映射：%v", a)
		}
	}
}
