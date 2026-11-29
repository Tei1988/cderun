//go:build runtime

package command

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nerdctlBurstRecords = 16000
const nerdctlBurstCommand = "yes nerdctl-stdout-record | head -n 16000; printf 'nerdctl-stdout-end\\n'; " +
	"yes nerdctl-stderr-record | head -n 16000 >&2; printf 'nerdctl-stderr-end\\n' >&2; exit 23"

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
		stdout, stderr, code, _ := runCderun(
			"--image", testImage, "--network", "none", "--tty=false", "--interactive=false",
			"alpine", "sh", "-c", nerdctlBurstCommand,
		)
		require.Equal(t, 23, code)
		assertNerdctlBurstOutput(t, stdout, stderr)
	})

	t.Run("same burst through nerdctl directly", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		var baseArgs []string
		if socket := os.Getenv("CDERUN_SOCKET_PATH"); socket != "" {
			baseArgs = []string{"--address=" + strings.TrimPrefix(socket, "unix://")}
		}
		command := func(ctx context.Context, args ...string) *exec.Cmd {
			return exec.CommandContext(ctx, "nerdctl", append(baseArgs, args...)...)
		}

		pullOutput, err := command(ctx, "pull", "--", testImage).CombinedOutput()
		require.NoError(t, err, "%s", pullOutput)
		idOutput, err := command(ctx, "create", "--net=none", "--", testImage, "sh", "-c", nerdctlBurstCommand).Output()
		require.NoError(t, err)
		id := strings.TrimSpace(string(idOutput))
		require.NotEmpty(t, id)
		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			out, err := command(cleanupCtx, "rm", "--force", "--", id).CombinedOutput()
			if err != nil {
				t.Errorf("nerdctl cleanup of %s failed: %v (%s)", id, err, out)
			}
		})

		var stdout, stderr bytes.Buffer
		start := command(ctx, "start", "--attach", "--", id)
		start.Stdout, start.Stderr = &stdout, &stderr
		var startErr *exec.ExitError
		require.ErrorAs(t, start.Run(), &startErr)
		require.Positive(t, startErr.ExitCode())
		t.Logf("nerdctl start exit status: %d", startErr.ExitCode())

		codeOutput, err := command(ctx, "wait", "--", id).CombinedOutput()
		require.NoError(t, err, "%s", codeOutput)
		require.Equal(t, "23", strings.TrimSpace(string(codeOutput)))
		assertNerdctlBurstOutput(t, stdout.String(), stderr.String())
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

func assertNerdctlBurstOutput(t *testing.T, stdout, stderr string) {
	t.Helper()
	assert.Equal(t, nerdctlBurstRecords, strings.Count(stdout, "nerdctl-stdout-record\n"), "stdout records")
	assert.Equal(t, nerdctlBurstRecords, strings.Count(stderr, "nerdctl-stderr-record\n"), "stderr records")
	assert.True(t, strings.HasSuffix(stdout, "nerdctl-stdout-end\n"), "stdout is missing its final marker")
	assert.True(t, strings.Contains(stderr, "nerdctl-stderr-end\n"), "stderr is missing its final marker")
}
