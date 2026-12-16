package safefile

import "os"

func writeTemp(p string, data []byte) error {
	return os.WriteFile(p+".tmp", data, 0o600)
}
