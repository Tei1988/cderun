package command

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"cderun/internal/config"
)

// See docs/features/nested-execution-control-socket.md under Socket Path Endpoint.
func TestUnit_ControlSocket_DialPath(t *testing.T) {
	t.Parallel()

	const dir = "/tmp/cderun-snap-example"
	const socket = dir + "/cderun.sock"
	assert.Equal(t, "/run/cderun/cderun.sock", controlSocketDialPath(&config.HostContext{
		Level: 1, SnapshotDir: dir, ControlSocket: socket,
	}))
	assert.Equal(t, socket, controlSocketDialPath(&config.HostContext{
		SnapshotDir: dir, ControlSocket: socket,
	}))
	assert.Equal(t, "/custom/client.sock", controlSocketDialPath(&config.HostContext{
		Level: 1, SnapshotDir: dir, ControlSocket: "/custom/client.sock",
	}))
}
