package secret

import (
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// Mask 是秘密被打码后显示的样子。
const Mask = "******"

// MinRedactLen 是登记打码的最短长度（按字符数）。少于 6 个字符的值不登记，
// 否则像 "admin"、"1234" 这样的普通文字会在所有日志里被打码，日志就没法看了。
const MinRedactLen = 6

// maxRedactEntries 限制登记表的大小，防止长期运行时无限增长占内存；满了就丢掉最早登记的。
const maxRedactEntries = 4096

var (
	redactMu    sync.RWMutex
	redactVals  []string          // 按登记先后排列
	redactSet   map[string]bool   // 用来去重
	redactRepl  *strings.Replacer // 由 redactVals 生成，长的排在前面
	redactDirty bool              // 登记表变了、替换器还没重新生成
)

// init 把打码函数登记给 errs：errs 不能导入 secret（secret 已经导入 errs），所以反过来由 secret 告诉 errs。
func init() {
	redactSet = map[string]bool{}
	errs.SetRedactor(Redact)
}

// RegisterRedact 登记一个秘密值；之后 Redact 会把文字里出现的它换成 ******。
// errs 的技术细节、execx 的命令输出都会经过 Redact（宪法第 23 条）。少于 6 个字符的值不登记。
func RegisterRedact(v string) {
	if utf8.RuneCountInString(v) < MinRedactLen {
		return
	}
	redactMu.Lock()
	defer redactMu.Unlock()
	if redactSet[v] {
		return
	}
	if len(redactVals) >= maxRedactEntries {
		delete(redactSet, redactVals[0])
		redactVals = redactVals[1:]
	}
	redactVals = append(redactVals, v)
	redactSet[v] = true
	// 替换器等到下一次打码时再生成：连续登记很多值时不用每次都重新生成。
	redactDirty = true
}

// replacer 返回当前的替换器，登记表变过就先重新生成。
// 长的值排在前面：一个秘密包含另一个秘密时，先整段替换长的，不留半截。
func replacer() *strings.Replacer {
	redactMu.RLock()
	r, dirty := redactRepl, redactDirty
	redactMu.RUnlock()
	if !dirty {
		return r
	}
	redactMu.Lock()
	defer redactMu.Unlock()
	if redactDirty {
		vals := append([]string(nil), redactVals...)
		sort.SliceStable(vals, func(i, j int) bool { return len(vals[i]) > len(vals[j]) })
		pairs := make([]string, 0, 2*len(vals))
		for _, v := range vals {
			pairs = append(pairs, v, Mask)
		}
		redactRepl = strings.NewReplacer(pairs...)
		redactDirty = false
	}
	return redactRepl
}

// Redact 把文字里所有已登记的秘密换成 ******。
func Redact(s string) string {
	if s == "" {
		return s
	}
	r := replacer()
	if r == nil {
		return s
	}
	return r.Replace(s)
}
