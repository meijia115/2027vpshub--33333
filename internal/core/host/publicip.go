package host

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// gcpMetadataURL 是 GCP 内部信息服务查第一块网卡公网 IPv4 的固定地址。
// 03 号要求外部请求只用 https；这是本机链路地址、只提供 http、不出公网，总指挥定为例外，只许访问这一个地址。
const gcpMetadataURL = "http://169.254.169.254/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip"

// metadataTimeout 是访问 GCP 信息服务的总超时；不在 GCP 上时这个地址不通，等太久会拖慢 vps status。
const metadataTimeout = 2 * time.Second

// metadataMaxBody 是最多读取的回应字节数：一个 IPv4 最长 15 字节，多读没有意义，还能防止被灌大量数据。
const metadataMaxBody = 64

// nonPublic4 是 netip 自带判断（回环、链路本地、组播、私有）以外，还要排除的 IPv4 网段。
// 文档保留段（192.0.2.0/24 等）不排除：真实网卡上不会出现，测试只许用它们当公网地址。
var nonPublic4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// newMetadataClient 自建客户端：超时 2 秒、不走代理（代理够不到本机链路地址，还可能泄露请求）、不跟随跳转。
func newMetadataClient() *http.Client {
	return &http.Client{
		Timeout:       metadataTimeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: noRedirect,
	}
}

// noRedirect 让客户端不跟随跳转：信息服务本来不会跳转，跳了就可能被引到别处，直接用这次回应（随后按状态码判为没查到）。
func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// interfaceAddrs 取本机全部网卡地址，是 Probe.Addrs 的默认值。
func interfaceAddrs() ([]netip.Addr, error) {
	list, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	out := make([]netip.Addr, 0, len(list))
	for _, a := range list {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ip, ok := netip.AddrFromSlice(n.IP); ok {
			out = append(out, ip.Unmap())
		}
	}
	return out, nil
}

// isPublic4 判断是不是公网 IPv4。
func isPublic4(a netip.Addr) bool {
	a = a.Unmap()
	if !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range nonPublic4 {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// isPublic6 判断是不是全球单播 IPv6：排除 ::1、fe80::/10、fc00::/7、组播和 IPv4 映射地址。
func isPublic6(a netip.Addr) bool {
	return a.Is6() && !a.Is4In6() && a.IsGlobalUnicast() && !a.IsPrivate()
}

// PublicIPs 自动查公网地址：先看本机网卡；本机没有公网 IPv4 且在 GCP 上时，再问 GCP 内部信息服务。
// 都没查到时返回 host.public_ip_unknown，由以后的 settings 模块让用户手动填写。
func (p *Probe) PublicIPs(ctx context.Context) (PublicIPs, error) {
	var v4, v6 []string
	var detail string
	if p.Addrs != nil {
		addrs, err := p.Addrs()
		if err != nil {
			detail = "读取网卡地址失败：" + err.Error()
		}
		for _, a := range addrs {
			switch {
			case isPublic4(a):
				v4 = append(v4, a.Unmap().String())
			case isPublic6(a):
				v6 = append(v6, a.String())
			}
		}
	}
	res := PublicIPs{IPv4: sortUniq(v4), IPv6: sortUniq(v6)}
	if len(res.IPv4) > 0 || len(res.IPv6) > 0 {
		res.Source = SourceInterface
	}
	if len(res.IPv4) == 0 && p.Cloud(ctx) == CloudGCP {
		if ip, ok := p.queryMetadata(ctx); ok {
			res.IPv4 = []string{ip.String()}
			res.Source = SourceGCPMetadata
		}
	}
	res.Found = len(res.IPv4) > 0 || len(res.IPv6) > 0
	if !res.Found {
		e := errs.New(errs.HostPublicIPUnknown, "", "")
		if detail != "" {
			e = e.WithDetail(detail)
		}
		return res, e
	}
	return res, nil
}

// sortUniq 排序去重；空列表返回 nil。
func sortUniq(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	slices.Sort(s)
	return slices.Compact(s)
}

// queryMetadata 向 GCP 内部信息服务查公网 IPv4。任何一步不对（连不上、状态码不是 200、回应头不是 Google、
// 内容超长、不是合法的公网 IPv4）都当作没查到，不报错：调用方随后会提示用户手动填写。
func (p *Probe) queryMetadata(ctx context.Context) (netip.Addr, bool) {
	if p.HTTPClient == nil || p.MetadataURL == "" {
		return netip.Addr{}, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.MetadataURL, nil)
	if err != nil {
		return netip.Addr{}, false
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := p.HTTPClient.Do(req)
	if err != nil {
		return netip.Addr{}, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Metadata-Flavor") != "Google" {
		return netip.Addr{}, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, metadataMaxBody+1))
	if err != nil || len(body) > metadataMaxBody {
		return netip.Addr{}, false
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(string(body)))
	if err != nil || !ip.Is4() || !isPublic4(ip) {
		return netip.Addr{}, false
	}
	return ip, true
}
