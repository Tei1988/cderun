package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Attached startup and cancellation follow docs/features/multi-runtime-support.md.
func TestUnit_NerdctlAttachedStart_CreatedTaskFailure(t *testing.T) {
	t.Parallel()

	execPath := filepath.Join(t.TempDir(), "nerdctl")
	script := `#!/bin/sh
case "$1" in
    start) exit 1 ;;
    inspect) echo created ;;
    wait) echo 'cannot wait for an unstarted task' >&2; exit 1 ;;
    rm) exit 0 ;;
    *) exit 1 ;;
esac
`
	require.NoError(t, os.WriteFile(execPath, []byte(script), 0755))
	rt, err := NewNerdctlRuntime("", WithNerdctlExecPath(execPath))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, rt.Close()) })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{})
	attachDone := make(chan error, 1)
	go func() {
		attachDone <- rt.AttachContainer(ctx, "created-id", false, nil, nil, nil, ready)
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("attachment did not become ready before startup")
	}
	require.ErrorContains(t, rt.StartContainer(ctx, "created-id"), `container state "created"`)
	code, err := rt.WaitContainer(ctx, "created-id")
	assert.Equal(t, -1, code)
	require.ErrorContains(t, err, `container state "created"`)
	require.NoError(t, <-attachDone)
	require.NoError(t, rt.RemoveContainer(ctx, "created-id"))
}

// Closing the runtime cancels an attachment that still awaits startup.
func TestUnit_NerdctlAttachedStart_CanceledBeforeStart(t *testing.T) {
	t.Parallel()

	rt, err := NewNerdctlRuntime("", WithNerdctlExecPath(filepath.Join(t.TempDir(), "missing-nerdctl")))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	attachCtx, cancelAttach := context.WithCancel(ctx)
	defer cancelAttach()
	ready := make(chan struct{})
	attachDone := make(chan error, 1)
	go func() {
		attachDone <- rt.AttachContainer(attachCtx, "canceled-id", false, nil, nil, nil, ready)
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("attachment did not become ready before startup")
	}
	require.NoError(t, rt.Close())
	require.ErrorIs(t, <-attachDone, context.Canceled)
	require.ErrorContains(t, rt.StartContainer(ctx, "canceled-id"), "nerdctl runtime is closed")
}

// See docs/features/multi-runtime-support.md under nerdctl (CLI-Based Engine).
func TestUnit_NerdctlAttachedStart_ReattachAfterCancellation(t *testing.T) {
	t.Parallel()

	rt, err := NewNerdctlRuntime("")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, rt.Close()) })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	attach := func() {
		t.Helper()
		attachCtx, cancelAttach := context.WithCancel(ctx)
		defer cancelAttach()
		ready := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- rt.AttachContainer(attachCtx, "retry-id", false, nil, nil, nil, ready)
		}()
		select {
		case <-ready:
		case err := <-done:
			t.Fatalf("attachment failed before acknowledging readiness: %v", err)
		case <-ctx.Done():
			t.Fatal("attachment did not become ready")
		}
		cancelAttach()
		require.ErrorIs(t, <-done, context.Canceled)
	}
	attach()
	attach()
}

// See docs/features/multi-runtime-support.md under nerdctl (CLI-Based Engine).
func TestUnit_NerdctlAttachedStart_WaitAndRemoveWithBlockedOutput(t *testing.T) {
	t.Parallel()

	execPath := filepath.Join(t.TempDir(), "nerdctl")
	script := `#!/bin/sh
case "$1" in
    start) printf output ;;
    inspect) echo exited ;;
    wait) echo 23 ;;
    rm) test "$2" = --force ;;
    *) exit 1 ;;
esac
`
	require.NoError(t, os.WriteFile(execPath, []byte(script), 0755))
	rt, err := NewNerdctlRuntime("", WithNerdctlExecPath(execPath))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, rt.Close()) })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	writer := blockedNerdctlWriter{writing: make(chan struct{}), release: make(chan struct{})}
	defer close(writer.release)
	ready := make(chan struct{})
	go func() {
		_ = rt.AttachContainer(ctx, "blocked-id", false, nil, writer, nil, ready)
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("attachment did not become ready")
	}
	require.NoError(t, rt.StartContainer(ctx, "blocked-id"))
	select {
	case <-writer.writing:
	case <-ctx.Done():
		t.Fatal("writer did not receive output")
	}
	code, err := rt.WaitContainer(ctx, "blocked-id")
	require.NoError(t, err)
	assert.Equal(t, 23, code)
	require.NoError(t, rt.RemoveContainer(ctx, "blocked-id"))
}

type blockedNerdctlWriter struct {
	writing chan struct{}
	release chan struct{}
}

func (w blockedNerdctlWriter) Write(p []byte) (int, error) {
	close(w.writing)
	<-w.release
	return len(p), nil
}
