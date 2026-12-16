package sites

import "strings"

// 注释里提到 sh -c、os.WriteFile、http.Get 都不算违规。
func words(s string) []string {
	return strings.Fields(s)
}
