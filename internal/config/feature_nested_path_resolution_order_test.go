package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// docs/features/nested-execution.md: sharing filesystem lookups must not
// translate a container destination or suppress translation of a host source.
func TestNestedPathResolutionOrder(t *testing.T) {
	t.Parallel()

	fs := &MockFileSystem{
		WD:      "/workspace/src",
		HomeDir: "/workspace",
		Dirs:    map[string]bool{"/": true, "/workspace": true, "/workspace/src": true, "/workspace/.git": true},
	}
	ctx := &HostContext{
		Level:  1,
		Mounts: []MountMapping{{Source: "/host/project", Target: "/workspace", Level: 1}},
	}

	for _, tc := range []struct{ expr, host, container string }{
		{"{{find_dir:.git}}", "/host/project", "/workspace"},
		{"~/src", "/host/project/src", "/workspace/src"},
	} {
		for _, kind := range []string{"mount", "device"} {
			for _, order := range []string{"source-first", "destination-first"} {
				t.Run(tc.expr+"/"+kind+"/"+order, func(t *testing.T) {
					r, err := NewExpressionResolverWithFS(ctx, fs)
					require.NoError(t, err)

					resolve := func(source, dest ConfigPath) (string, string) {
						t.Helper()
						if kind == "mount" {
							m, err := (MountConfig{Type: "bind", Source: source, Target: dest}).Resolve(r)
							require.NoError(t, err)
							return m.Source, m.Target
						}
						d, err := (DeviceConfig{Source: source, Destination: dest}).Resolve(r)
						require.NoError(t, err)
						return d.PathOnHost, d.PathInContainer
					}

					p := ConfigPath{Raw: tc.expr}
					if order == "destination-first" {
						// Use an unrelated literal so the destination sees the expression first.
						_, dest := resolve(ConfigPath{Raw: "/other"}, p)
						require.Equal(t, tc.container, dest)
					}
					host, dest := resolve(p, p)
					require.Equal(t, tc.host, host)
					require.Equal(t, tc.container, dest)
				})
			}
		}
	}
}
