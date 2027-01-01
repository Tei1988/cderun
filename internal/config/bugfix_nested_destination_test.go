package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// docs/features/value-resolution.md and nested-execution.md: only host paths
// are translated. A container destination still sees the original base values.
func TestNestedDestination(t *testing.T) {
	t.Parallel()

	fs := &MockFileSystem{WD: "/workspace/src", HomeDir: "/local", Dirs: map[string]bool{"/": true, "/workspace": true, "/workspace/src": true, "/workspace/.git": true}}
	ctx := &HostContext{
		Level: 2, HomeDir: "/host", WorkingDir: "/host/project", UID: "42", GID: "43",
		Mounts: []MountMapping{
			{Source: "/old", Target: "/workspace", Level: 1},
			{Source: "/host/project", Target: "/workspace", Level: 2},
		},
	}
	r, err := NewExpressionResolverWithFS(ctx, fs)
	require.NoError(t, err)

	for _, tc := range []struct{ expr, source, target string }{
		{"{{BASE_PWD}}", "/host/project", "/host/project"},
		{"{{PWD}}", "/host/project/src", "/workspace/src"},
		{"{{find_dir:.git}}", "/host/project", "/workspace"},
		{"{{find_dir:missing:-{{BASE_PWD}}}}", "/host/project", "/host/project"},
		{"{{BASE_HOME}}", "/host", "/host"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p := ConfigPath{Raw: tc.expr}
			m, err := (MountConfig{Type: "bind", Source: p, Target: p}).Resolve(r)
			require.NoError(t, err)
			require.Equal(t, tc.source, m.Source)
			require.Equal(t, tc.target, m.Target)
		})
	}

	ids, err := r.WithoutReverseResolution().ResolveString("{{BASE_UID}}:{{BASE_GID}}")
	require.NoError(t, err)
	require.Equal(t, "42:43", ids)

	_, err = (MountConfig{Type: "bind", Source: ConfigPath{Raw: "/workspace"}, Target: ConfigPath{Raw: "relative"}}).Resolve(r)
	require.ErrorContains(t, err, "mount target must be an absolute path")

	d, err := (DeviceConfig{Source: ConfigPath{Raw: "/workspace/dev"}, Destination: ConfigPath{Raw: "{{BASE_HOME}}/dev"}}).Resolve(r)
	require.NoError(t, err)
	require.Equal(t, "/host/project/dev", d.PathOnHost)
	require.Equal(t, "/host/dev", d.PathInContainer)
}

// docs/features/nested-execution.md: a shared workspace stays mounted at
// its original path even after cd inside the parent container.
func TestWorkspaceMountAfterChdir(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, cwd, root string
		ctx             *HostContext
	}{
		{"base", "/project/src", "/project/src", nil},
		{"nested", "/project/src", "/project", &HostContext{
			Level: 1, WorkingDir: "/project",
			Mounts: []MountMapping{{Source: "/project", Target: "/project", Level: 1}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewExpressionResolverWithFS(tc.ctx, &MockFileSystem{WD: tc.cwd, HomeDir: "/home/user"})
			require.NoError(t, err)
			root := ConfigPath{Raw: "{{BASE_PWD}}"}
			m, err := (MountConfig{Type: "bind", Source: root, Target: root}).Resolve(r)
			require.NoError(t, err)
			require.Equal(t, tc.root, m.Source)
			require.Equal(t, tc.root, m.Target)
			workdir, err := r.ResolveString("{{PWD}}")
			require.NoError(t, err)
			require.Equal(t, tc.cwd, workdir)
		})
	}
}
