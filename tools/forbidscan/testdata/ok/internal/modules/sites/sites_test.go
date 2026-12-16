package sites

import (
	"net/http"
	"os"
	"testing"
)

func TestDemo(t *testing.T) {
	_ = os.WriteFile(t.TempDir()+"/a.txt", []byte("sh -c 只是测试字符串"), 0o600)
	_, _ = http.Get("http://127.0.0.1:1/")
}
