package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"github.com/spf13/cobra"

	"cderun/internal/config"
)

func runCderun(args ...string) (stdout, stderr string, exitCode int, err error) {
	return runCderunCore(nil, args...)
}

func runCderunCore(stdin io.Reader, args ...string) (stdout, stderr string, exitCode int, err error) {
	return runCderunWithLoader(nil, stdin, args...)
}

// Keep real filesystem operations (including sockets) separate from config discovery.
func emptyConfigLoader() *config.ConfigLoader {
	return config.NewConfigLoaderWithFS(&config.MockFileSystem{WD: "/project", HomeDir: "/home/test"})
}

func runCderunWithLoader(loader *config.ConfigLoader, stdin io.Reader, args ...string) (stdout, stderr string, exitCode int, err error) {
	var outBuf, errBuf bytes.Buffer

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	capturedExitCode := 0
	execErr := ExecuteContextWithOptions(ctx, append([]string{"cderun"}, args...), func(o *rootOptions, cmd *cobra.Command) {
		if loader != nil {
			o.configLoader = loader
		}
		o.exitFunc = func(code int) {
			capturedExitCode = code
		}
		o.mountInfoReader = &stubMountInfoReader{}
		o.socketGIDGetter = func(fs config.FileSystem, path string) (string, error) {
			return "", nil
		}
		if stdin != nil {
			cmd.SetIn(stdin)
		}
		cmd.SetOut(&outBuf)
		cmd.SetErr(&errBuf)
	})

	var exitErr *ExitCodeError
	if errors.As(execErr, &exitErr) {
		capturedExitCode = exitErr.Code
	}

	return outBuf.String(), errBuf.String(), capturedExitCode, execErr
}

type stubMountInfoReader struct{}

func (stubMountInfoReader) ReadMountInfo(fs config.FileSystem) ([]byte, error) {
	return []byte{}, nil
}
