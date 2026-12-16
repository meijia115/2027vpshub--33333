//go:build linux || darwin

package host

import (
	"path/filepath"
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func TestDiskFree(t *testing.T) {
	got, err := DiskFree(t.TempDir())
	if err != nil {
		t.Fatalf("不应出错：%v", err)
	}
	if got.Total == 0 || got.Available > got.Total {
		t.Fatalf("容量不合理：%+v", got)
	}
}

func TestDiskFreeMissing(t *testing.T) {
	_, err := DiskFree(filepath.Join(t.TempDir(), "不存在"))
	if !errs.Is(err, errs.HostReadFailed) {
		t.Fatalf("路径不存在应返回 host.read_failed：%v", err)
	}
}
