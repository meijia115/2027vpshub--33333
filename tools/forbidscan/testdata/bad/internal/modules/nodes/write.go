package nodes

import "os"

// 注释里写 sh -c 不算违规。
func save(data []byte) error {
	return os.WriteFile("/etc/fake/demo.conf", data, 0o644)
}
