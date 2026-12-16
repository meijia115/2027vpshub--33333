package cli

import runner "os/exec"

var script = []string{"/bin/bash", "-lc", "ls"}

const tip = "不能这样写 bash -c ls"

func start() *runner.Cmd {
	return runner.Command(script[0], script[1:]...)
}
