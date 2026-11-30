//go:build !linux

package runtime

import "os/exec"

func isolateNerdctlProcessGroup(_ *exec.Cmd) {}
