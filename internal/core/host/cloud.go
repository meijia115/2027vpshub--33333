package host

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// 云厂商识别结果。
const (
	CloudGCP   = "gcp"
	CloudOther = "other"
)

// Cloud 只看本机 DMI 信息判断云厂商，不联网：联网判断会拖慢启动，还可能被别人的服务冒充。
// product_name 是 Google Compute Engine 或 sys_vendor 是 Google 时返回 gcp，其余（包括读不到）返回 other。
func (p *Probe) Cloud(ctx context.Context) string {
	if readTrim(filepath.Join(p.Paths.DMIDir, "product_name")) == "Google Compute Engine" {
		return CloudGCP
	}
	if readTrim(filepath.Join(p.Paths.DMIDir, "sys_vendor")) == "Google" {
		return CloudGCP
	}
	return CloudOther
}

// readTrim 读取一个小文件并去掉首尾空白；读不到时返回空字符串。
func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
