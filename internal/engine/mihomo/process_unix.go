//go:build linux || darwin

package mihomo

import "os/exec"

func hideCommand(*exec.Cmd) {}

func startProcess(cmd *exec.Cmd) (func(), error) {
	return func() {}, cmd.Start()
}
