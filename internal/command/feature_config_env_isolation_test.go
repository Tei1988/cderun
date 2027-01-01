package command

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cderun/internal/config"
	"cderun/internal/logging"
)

// docs/features/argument-priority-logic.md: explicit environment paths take
// precedence over discovery, so isolated commands must hide both overrides.
func TestIsolatedConfigPaths(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"CDERUN_CONFIG", "CDERUN_TOOL_CONFIG"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			fs := &config.MockFileSystem{Env: map[string]string{key: "/external.yaml", "CDERUN_IMAGE": "alpine"}}
			o := defaultOptions()
			o.fs = fs
			o.logger = logging.NewLogger()
			isolateConfig(&o)
			_, _, global, tools, err := o.loadConfigs(newRootCmd(&o))
			require.NoError(t, err)
			require.Empty(t, global)
			require.Empty(t, tools)
			require.Equal(t, "alpine", o.configPathEnv("CDERUN_IMAGE"))
			require.Equal(t, "/external.yaml", fs.Getenv(key))
		})
	}
}
