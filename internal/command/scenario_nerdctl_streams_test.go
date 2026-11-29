//go:build runtime

package command

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// See docs/features/multi-runtime-support.md under nerdctl (CLI-Based Engine).
func TestRuntime_Nerdctl_AttachedStart(t *testing.T) {
	if os.Getenv("CDERUN_ENGINE") != "nerdctl" {
		t.Skip("requires the nerdctl engine")
	}

	t.Run("short command streams and exit code", func(t *testing.T) {
		stdout, stderr, code, _ := runCderun(
			"--image", testImage, "--network", "none", "--tty=false", "--interactive=false",
			"alpine", "sh", "-c", "printf nerdctl-out; printf nerdctl-err >&2; exit 23",
		)
		require.Equal(t, 23, code, "stderr: %s", stderr)
		assert.Equal(t, "nerdctl-out", stdout)
		assert.Contains(t, stderr, "nerdctl-err")
	})

	t.Run("burst output drains through exit", func(t *testing.T) {
		const records = 16000
		stdout, stderr, code, _ := runCderun(
			"--image", testImage, "--network", "none", "--tty=false", "--interactive=false",
			"alpine", "sh", "-c",
			"yes nerdctl-stdout-record | head -n 16000; printf 'nerdctl-stdout-end\\n'; "+
				"yes nerdctl-stderr-record | head -n 16000 >&2; printf 'nerdctl-stderr-end\\n' >&2; exit 23",
		)
		require.Equal(t, 23, code)
		assert.Equal(t, records, strings.Count(stdout, "nerdctl-stdout-record\n"))
		assert.Equal(t, records, strings.Count(stderr, "nerdctl-stderr-record\n"))
		assert.True(t, strings.HasSuffix(stdout, "nerdctl-stdout-end\n"))
		assert.Contains(t, stderr, "nerdctl-stderr-end\n")
	})

	t.Run("nested control socket", func(t *testing.T) {
		binary, err := findCderunBinary()
		require.NoError(t, err)
		stdout, stderr, code, _ := runCderun(
			"--image", testImage, "--network", "none", "--tty=false", "--interactive=false",
			"--mount-cderun", "--mount-cderun-path", binary,
			"--mount-cderun-socket", "--mount-socket=false",
			"alpine", "cderun", "--engine", "nerdctl", "--pull", "never",
			"--image", testImage, "--network", "none", "--tty=false", "--interactive=false", "--log-level", "debug",
			"alpine", "sh", "-c", "printf nested-out; printf nested-err >&2; exit 29",
		)
		require.Equal(t, 29, code, "stderr: %s", stderr)
		assert.Equal(t, "nested-out", stdout)
		assert.Contains(t, stderr, "nested-err")
		assert.Contains(t, stderr, "Dispatching StartContainer via Control Socket client")
	})
}
