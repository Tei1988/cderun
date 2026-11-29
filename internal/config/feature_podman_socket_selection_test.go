package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// See docs/features/command-line-options.md under --engine.
func TestUnit_Resolver_PodmanSocketSelection(t *testing.T) {
	t.Parallel()

	const (
		userSocket   = "/run/user/1234/podman/podman.sock"
		systemSocket = "/run/podman/podman.sock"
	)
	for _, tc := range []struct {
		name   string
		engine string
		socket string
		host   *HostContext
		user   bool
		system bool
		want   string
	}{
		{name: "explicit engine with rootless socket", engine: "podman", user: true, want: userSocket},
		{name: "explicit engine with both sockets", engine: "podman", user: true, system: true, want: userSocket},
		{name: "automatic detection with both sockets", user: true, system: true, want: userSocket},
		{name: "automatic detection with rootless socket", user: true, want: userSocket},
		{name: "nested execution uses its local UID", engine: "podman", host: &HostContext{Level: 1, UID: "5678"}, user: true, want: userSocket},
		{name: "system socket fallback", engine: "podman", system: true, want: systemSocket},
		{name: "system default when neither exists", engine: "podman", want: systemSocket},
		{name: "explicit system socket", engine: "podman", socket: systemSocket, user: true, system: true, want: systemSocket},
		{name: "explicit UNIX URL", engine: "podman", socket: "unix://" + systemSocket, user: true, system: true, want: systemSocket},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := &MockFileSystem{
				WD:       "/work",
				UIDValue: new(1234),
				Env:      make(map[string]string),
				Files:    make(map[string][]byte),
			}
			if tc.engine != "" {
				fs.Env["CDERUN_ENGINE"] = tc.engine
			}
			if tc.socket != "" {
				fs.Env["CDERUN_SOCKET_PATH"] = tc.socket
			}
			if tc.user {
				fs.Files[userSocket] = nil
			}
			if tc.system {
				fs.Files[systemSocket] = nil
			}

			res, err := ResolveWithFS("", nil, nil, &CDERunConfig{HostContext: tc.host}, fs)
			require.NoError(t, err)
			assert.Equal(t, "podman", res.Engine)
			assert.Equal(t, tc.want, res.SocketPath)
		})
	}
}
