package sites

import (
	"context"
	"os/exec"
)

func run(ctx context.Context) error {
	return exec.CommandContext(ctx, "sh", "-c", "echo 示例").Run()
}
