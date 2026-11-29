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
