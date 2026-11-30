//go:build runtime

package command

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nerdctlBurstRecords = 16000
const nerdctlBurstCommand = `emit() {
	yes "$1" | head -n "$3" | awk '{ print $0, NR }'
	printf '%s\n' "$2"
}
emit nerdctl-stdout-record nerdctl-stdout-end "$1" | tee /burst-output/stdout || exit 24
emit nerdctl-stderr-record nerdctl-stderr-end "$1" | tee /burst-output/stderr >&2 || exit 24
exit "$2"`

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

	for attempt := 1; attempt <= 2; attempt++ {
		exitCodes := []int{0, 23}
		if attempt%2 == 0 {
			exitCodes[0], exitCodes[1] = exitCodes[1], exitCodes[0]
		}
		for _, exitCode := range exitCodes {
			t.Run(fmt.Sprintf("burst comparison %d exit %d", attempt, exitCode), func(t *testing.T) {
				direct := func(t *testing.T) { testNerdctlBurst(t, true, exitCode) }
				cderun := func(t *testing.T) { testCderunContainerdBurst(t, exitCode) }
				if attempt%2 == 0 {
					t.Run("direct nerdctl", direct)
					t.Run("cderun", cderun)
				} else {
					t.Run("cderun", cderun)
					t.Run("direct nerdctl", direct)
				}
			})
		}
	}

	for _, exitCode := range []int{0, 23} {
		t.Run(fmt.Sprintf("detached nerdctl logs exit %d", exitCode), func(t *testing.T) {
			testNerdctlBurst(t, false, exitCode)
		})
	}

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

// TestRuntime_ContainerdAPI_BurstStreams runs the same workload as the nerdctl CLI comparison.
func TestRuntime_ContainerdAPI_BurstStreams(t *testing.T) {
	if os.Getenv("CDERUN_ENGINE") != "containerd" {
		t.Skip("requires the containerd API engine")
	}
	for attempt := 1; attempt <= 2; attempt++ {
		for _, exitCode := range []int{0, 23} {
			t.Run(fmt.Sprintf("burst %d exit %d", attempt, exitCode), func(t *testing.T) {
				testCderunContainerdBurst(t, exitCode)
			})
		}
	}
}

func testCderunContainerdBurst(t *testing.T, exitCode int) {
	t.Helper()
	captureDir := t.TempDir()
	started := time.Now()
	stdout, stderr, code, err := runCderun(
		"--image", testImage, "--network", "host", "--tty=false", "--interactive=false",
		"--log-level", "trace", "--log-format", "text", "--log-timestamp=true",
		"--mount", nerdctlBurstMount(captureDir),
		"alpine", "sh", "-c", nerdctlBurstCommand, "burst", strconv.Itoa(nerdctlBurstRecords), strconv.Itoa(exitCode),
	)
	t.Logf("cderun completed in %s (exit code %d)", time.Since(started), code)
	phases := []string{
		"Creating container", "Starting container", "Waiting for container",
		"AttachContainer finished", "IO finished", "finished with exit code",
		"Waiting for remaining output", "AttachContainer timed out", "Removing container",
		"failed to remove container", "failed to wait for container",
		"WaitContainer returned", "RemoveContainer returned",
	}
	for line := range strings.SplitSeq(stderr, "\n") {
		if !strings.Contains(line, " [") {
			continue
		}
		for _, phase := range phases {
			if strings.Contains(line, phase) {
				t.Log(line)
				break
			}
		}
	}
	assert.Equal(t, exitCode, code, "cderun error: %v", err)
	checkNerdctlBurstCapture(t, captureDir)
	checkNerdctlBurstOutput(t, "attach", stdout, stderr, true)
}

func testNerdctlBurst(t *testing.T, attach bool, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	captureDir := t.TempDir()
	var baseArgs []string
	if socket := os.Getenv("CDERUN_SOCKET_PATH"); socket != "" {
		baseArgs = []string{"--address=" + strings.TrimPrefix(socket, "unix://")}
	}
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "nerdctl", append(baseArgs, args...)...)
	}

	started := time.Now()
	createArgs := []string{"create"}
	if !attach {
		createArgs = []string{"run", "--detach"}
	}
	createArgs = append(createArgs, "--net=host", "--mount", nerdctlBurstMount(captureDir),
		"--", testImage, "sh", "-c", nerdctlBurstCommand, "burst", strconv.Itoa(nerdctlBurstRecords), strconv.Itoa(exitCode))
	idOutput, err := command(ctx, createArgs...).Output()
	t.Logf("nerdctl %s (attach=%t): %s", createArgs[0], attach, time.Since(started))
	require.NoError(t, err)
	id := strings.TrimSpace(string(idOutput))
	require.NotEmpty(t, id)
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		started := time.Now()
		out, err := command(cleanupCtx, "rm", "--force", "--", id).CombinedOutput()
		t.Logf("nerdctl rm: %s", time.Since(started))
		if err != nil {
			t.Errorf("nerdctl cleanup of %s failed: %v (%s)", id, err, out)
		}
	})

	var stdout, stderr bytes.Buffer
	if attach {
		start := command(ctx, "start", "--attach", "--", id)
		start.Stdout, start.Stderr = &stdout, &stderr
		started = time.Now()
		err = start.Run()
		t.Logf("nerdctl start --attach: %s", time.Since(started))
		if exitCode == 0 {
			assert.NoError(t, err)
		} else {
			var startErr *exec.ExitError
			if assert.ErrorAs(t, err, &startErr) {
				assert.Positive(t, startErr.ExitCode())
				t.Logf("nerdctl start exit status: %d", startErr.ExitCode())
			}
		}
		t.Logf("nerdctl start stderr contains fatal diagnostic: %t", strings.Contains(stderr.String(), " level=fatal "))
	}

	started = time.Now()
	codeOutput, err := command(ctx, "wait", "--", id).CombinedOutput()
	t.Logf("nerdctl wait: %s", time.Since(started))
	require.NoError(t, err, "%s", codeOutput)
	assert.Equal(t, strconv.Itoa(exitCode), strings.TrimSpace(string(codeOutput)))
	checkNerdctlBurstCapture(t, captureDir)
	if attach {
		checkNerdctlBurstOutput(t, "attach", stdout.String(), stderr.String(), true)
	}
	// Read logs before the cleanup registered above removes the container.
	observeFrom := time.Now()
	for _, delay := range []time.Duration{0, 250 * time.Millisecond, 2 * time.Second, 10 * time.Second} {
		select {
		case <-ctx.Done():
			t.Fatalf("saved log observation interrupted: %v", ctx.Err())
		case <-time.After(time.Until(observeFrom.Add(delay))):
		}
		elapsed := time.Since(observeFrom)
		logs, err := command(ctx, "logs", "--", id).CombinedOutput()
		t.Logf("nerdctl logs at +%s took %s: bytes=%d, error=%v",
			elapsed, time.Since(observeFrom)-elapsed, len(logs), err)
		if err != nil {
			t.Logf("nerdctl logs diagnostic: %.256q", logs)
			continue
		}
		if checkNerdctlBurstOutput(t, "saved logs", string(logs), string(logs), false) {
			t.Logf("saved logs complete at +%s", elapsed)
			return
		}
	}
	t.Log("saved logs remained incomplete through the final observation")
	if !attach {
		t.Error("detached saved logs did not contain the complete output")
	}
}

func nerdctlBurstMount(dir string) string {
	return "type=bind,source=" + dir + ",target=/burst-output"
}

func checkNerdctlBurstCapture(t *testing.T, dir string) {
	t.Helper()
	stdout, stdoutErr := os.ReadFile(filepath.Join(dir, "stdout"))
	stderr, stderrErr := os.ReadFile(filepath.Join(dir, "stderr"))
	assert.NoError(t, stdoutErr, "read container stdout capture")
	assert.NoError(t, stderrErr, "read container stderr capture")
	checkNerdctlBurstOutput(t, "container capture", string(stdout), string(stderr), true)
}

func checkNerdctlBurstOutput(t *testing.T, source, stdout, stderr string, strict bool) bool {
	t.Helper()
	complete := true
	for _, stream := range []struct{ name, output string }{{"stdout", stdout}, {"stderr", stderr}} {
		seen := make([]bool, nerdctlBurstRecords+1)
		count, last, duplicates, malformed := 0, 0, 0, 0
		prefix := "nerdctl-" + stream.name + "-record "
		end := "nerdctl-" + stream.name + "-end"
		marker := strings.Contains(stream.output, "\n"+end+"\n") || strings.HasPrefix(stream.output, end+"\n")
		for line := range strings.SplitSeq(stream.output, "\n") {
			if record, ok := strings.CutPrefix(line, prefix); ok {
				number, err := strconv.Atoi(record)
				if err != nil || number <= 0 || number > nerdctlBurstRecords {
					malformed++
					if malformed == 1 {
						t.Logf("%s %s first malformed record: %.160q", source, stream.name, line)
					}
					continue
				}
				if seen[number] {
					duplicates++
				} else {
					count++
				}
				seen[number], last = true, number
			}
		}
		firstMissing := 0
		for number := 1; number <= nerdctlBurstRecords; number++ {
			if !seen[number] {
				firstMissing = number
				break
			}
		}
		t.Logf("%s %s: records=%d/%d first missing=%d last received=%d duplicates=%d malformed=%d end=%t",
			source, stream.name, count, nerdctlBurstRecords, firstMissing, last, duplicates, malformed, marker)
		complete = complete && count == nerdctlBurstRecords && duplicates == 0 && malformed == 0 && marker
		if strict {
			assert.Equal(t, nerdctlBurstRecords, count, "%s %s records", source, stream.name)
			assert.Zero(t, duplicates, "%s %s duplicate records", source, stream.name)
			assert.Zero(t, malformed, "%s %s malformed records", source, stream.name)
			assert.True(t, marker, "%s %s is missing its final marker", source, stream.name)
		}
	}
	return complete
}
