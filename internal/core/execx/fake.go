package execx

import (
	"context"
	"sync"
)

// Call 是假执行器记下的一次调用。
type Call struct {
	Name string
	Args []string
}

// HandlerFunc 决定假执行器对某个程序的一次调用返回什么。
type HandlerFunc func(ctx context.Context, args []string) (Result, error)

// Fake 是给其他包测试用的假执行器：记下每次调用的程序名和参数，按预设返回结果，不真的执行任何命令。
// 零值可以直接用；没有预设的程序一律返回"成功、没有输出"。可以被多个协程同时使用。
type Fake struct {
	mu       sync.Mutex
	handlers map[string]HandlerFunc
	calls    []Call
}

// Set 预设某个程序每次调用都返回固定的结果和错误。
func (f *Fake) Set(name string, res Result, err error) {
	f.SetFunc(name, func(context.Context, []string) (Result, error) { return res, err })
}

// SetFunc 预设某个程序的处理函数，可以按参数决定返回什么（例如读取参数里的文件内容来判断检查是否通过）。
func (f *Fake) SetFunc(name string, fn HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.handlers == nil {
		f.handlers = map[string]HandlerFunc{}
	}
	f.handlers[name] = fn
}

// Run 记下调用并按预设返回；实现 Runner 接口。
func (f *Fake) Run(ctx context.Context, name string, args ...string) (Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, Call{Name: name, Args: append([]string(nil), args...)})
	fn := f.handlers[name]
	f.mu.Unlock()
	if fn == nil {
		return Result{}, nil
	}
	return fn(ctx, args)
}

// Calls 返回到目前为止的全部调用（副本）。
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Call, len(f.calls))
	for i, c := range f.calls {
		out[i] = Call{Name: c.Name, Args: append([]string(nil), c.Args...)}
	}
	return out
}

// Reset 清空调用记录，预设保留。
func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}
