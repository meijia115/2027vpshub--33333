package execx

import (
	"context"
	"os/exec"
)

// Run 只接受程序名和参数列表。
func Run(ctx context.Context, name string, args ...string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}
