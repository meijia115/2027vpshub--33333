//go:build !linux && !darwin

package host

import (
	"testing"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

func TestDiskFreeUnsupported(t *testing.T) {
	if _, err := DiskFree(t.TempDir()); !errs.Is(err, errs.HostUnsupported) {
		t.Fatalf("这个系统上应返回 host.unsupported：%v", err)
	}
}
