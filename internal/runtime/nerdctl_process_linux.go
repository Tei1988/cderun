package runtime

import (
	"os/exec"
	"syscall"
)

// Keep terminal signals in cderun's process group. Both cderun and an
// attached nerdctl process would otherwise forward them to the container.
func isolateNerdctlProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
