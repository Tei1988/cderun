package command

import (
	"fmt"
	"path/filepath"
	"strings"

	"cderun/internal/config"
	"cderun/internal/container"
	"cderun/internal/logging"
	"cderun/internal/runtime/controlsocket"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

const controlSocketMountPath = "/run/cderun/cderun.sock"

func controlSocketDialPath(hostCtx *config.HostContext) string {
	if hostCtx.Level > 0 && hostCtx.SnapshotDir != "" &&
		hostCtx.ControlSocket == filepath.Join(hostCtx.SnapshotDir, "cderun.sock") {
		return controlSocketMountPath
	}
	return hostCtx.ControlSocket
}

// createSnapshot creates a snapshot directory and returns (containerDir, hostDir, ctrlServer, error).
// containerDir is the path inside the current container (used for file I/O and cleanup).
// hostDir is the resolved host path (used as mount source for the next container).
func createSnapshot(logger *logging.Logger, fs config.FileSystem, globalCfg *config.CDERunConfig, toolsCfg config.ToolsConfig, currentMounts []container.Mount, reader mountInfoReader, mountCderunSocket bool) (string, string, *controlsocket.Server, error) {
	id := uuid.New().String()
	snapshotDir := filepath.Join(resolveSnapshotBaseDir(fs, globalCfg), "cderun-snap-"+id)

	hostCtx := buildSnapshotHostContext(logger, fs, globalCfg.HostContext, currentMounts, reader)

	// MkdirAll uses the container-local path; this works because we are running inside the container.
	if err := fs.MkdirAll(snapshotDir, 0o700); err != nil {
		return "", "", nil, fmt.Errorf("failed to create snapshot directory: %w", err)
	}

	var ctrlServer *controlsocket.Server
	var success bool
	defer func() {
		if !success {
			if ctrlServer != nil {
				if err := ctrlServer.Close(); err != nil {
					logger.Debug("failed to close control socket server: %v", err)
				}
			}
			if err := cleanupSnapshot(fs, snapshotDir); err != nil {
				logger.Debug("failed to cleanup snapshot directory %s: %v", snapshotDir, err)
			}
		}
	}()

	hostSnapshotDir, err := resolveHostSnapshotDir(fs, globalCfg, &hostCtx, snapshotDir)
	if err != nil {
		return "", "", nil, err
	}
	hostCtx.SnapshotDir = hostSnapshotDir

	server, err := startSnapshotControlSocket(fs, logger, &hostCtx, snapshotDir, hostSnapshotDir, mountCderunSocket)
	if err != nil {
		return "", "", nil, err
	}
	ctrlServer = server

	populateHostContextPaths(fs, logger, &hostCtx)

	if err := writeSnapshotConfigFiles(fs, snapshotDir, globalCfg, toolsCfg, &hostCtx); err != nil {
		return "", "", nil, err
	}

	success = true
	return snapshotDir, hostSnapshotDir, ctrlServer, nil
}

func buildSnapshotHostContext(logger *logging.Logger, fs config.FileSystem, baseHostCtx *config.HostContext, currentMounts []container.Mount, reader mountInfoReader) config.HostContext {
	var hostCtx config.HostContext
	if baseHostCtx != nil {
		hostCtx = baseHostCtx.DeepCopy()
	}

	// Increment level first so mounts are recorded at the correct level
	hostCtx.Level++

	// Map current mounts into HostContext.Mounts
	if len(currentMounts) > 0 {
		neededCap := len(hostCtx.Mounts) + len(currentMounts) + 1
		if cap(hostCtx.Mounts) < neededCap {
			buf := make([]config.MountMapping, len(hostCtx.Mounts), neededCap)
			copy(buf, hostCtx.Mounts)
			hostCtx.Mounts = buf
		}
		for _, m := range currentMounts {
			if m.Type == "bind" {
				hostCtx.Mounts = append(hostCtx.Mounts, config.MountMapping{
					Source: m.Source,
					Target: m.Target,
					Level:  hostCtx.Level,
				})
			}
		}
	}

	// Discover OverlayFS upperdir and add as root mapping before path resolution
	if upperDir, err := discoverOverlayUpperDir(fs, reader); err == nil && upperDir != "" {
		logger.Debug("Discovered OverlayFS upperdir: %s", upperDir)
		hostCtx.Mounts = append(hostCtx.Mounts, config.MountMapping{
			Source: upperDir,
			Target: "/",
			Level:  hostCtx.Level,
		})
	}

	return hostCtx
}

func resolveHostSnapshotDir(fs config.FileSystem, globalCfg *config.CDERunConfig, hostCtx *config.HostContext, snapshotDir string) (string, error) {
	if globalCfg.HostContext == nil || globalCfg.HostContext.Level == 0 {
		return snapshotDir, nil
	}

	r, err := config.NewExpressionResolverWithFS(hostCtx, fs)
	if err != nil {
		return "", fmt.Errorf("failed to create expression resolver: %w", err)
	}
	resolvedSnapshotDir, err := config.ResolvePath(snapshotDir, "", r)
	if err != nil {
		return "", fmt.Errorf("failed to resolve snapshot directory to host path: %w", err)
	}
	if resolvedSnapshotDir == "" {
		return "", fmt.Errorf("failed to resolve snapshot directory: empty result")
	}
	return resolvedSnapshotDir, nil
}

func startSnapshotControlSocket(fs config.FileSystem, logger *logging.Logger, hostCtx *config.HostContext, snapshotDir, hostSnapshotDir string, mountCderunSocket bool) (*controlsocket.Server, error) {
	if !mountCderunSocket {
		return nil, nil
	}

	containerSocketPath := filepath.Join(snapshotDir, "cderun.sock")
	hostSocketPath := filepath.Join(hostSnapshotDir, "cderun.sock")
	hostCtx.ControlSocket = hostSocketPath

	if isRealFileSystem(fs) {
		ctrlServer := controlsocket.NewServer(containerSocketPath, logger)
		if err := ctrlServer.Start(); err != nil {
			return nil, fmt.Errorf("failed to start control socket server: %w", err)
		}
		return ctrlServer, nil
	}
	return nil, nil
}

func populateHostContextPaths(fs config.FileSystem, logger *logging.Logger, hostCtx *config.HostContext) {
	exePath, err := fs.Executable()
	if err == nil {
		hostCtx.BinPath = exePath
	} else {
		logger.Debug("failed to get executable path for snapshot: %v", err)
	}

	if hostCtx.WorkingDir == "" {
		pwd, err := fs.Getwd()
		if err == nil {
			hostCtx.WorkingDir = pwd
		} else {
			logger.Debug("failed to get working directory for snapshot: %v", err)
		}
	}

	if hostCtx.HomeDir == "" {
		home, err := fs.UserHomeDir()
		if err == nil {
			hostCtx.HomeDir = home
		} else {
			logger.Debug("failed to get home directory for snapshot: %v", err)
		}
	}

	if hostCtx.UID == "" {
		uid := fs.Getuid()
		if uid >= 0 {
			hostCtx.UID = fmt.Sprintf("%d", uid)
		} else if envUID := fs.Getenv("UID"); envUID != "" {
			hostCtx.UID = envUID
		} else {
			hostCtx.UID = "0"
		}
	}

	if hostCtx.GID == "" {
		gid := fs.Getgid()
		if gid >= 0 {
			hostCtx.GID = fmt.Sprintf("%d", gid)
		} else if envGID := fs.Getenv("GID"); envGID != "" {
			hostCtx.GID = envGID
		} else {
			hostCtx.GID = "0"
		}
	}
}

func writeSnapshotConfigFiles(fs config.FileSystem, snapshotDir string, globalCfg *config.CDERunConfig, toolsCfg config.ToolsConfig, hostCtx *config.HostContext) error {
	// Create a temporary config for marshaling to avoid side effects on the caller's config
	snapshotCfg := globalCfg.DeepCopy()
	snapshotCfg.HostContext = hostCtx

	// Create a copy of toolsCfg to avoid side effects
	snapshotToolsCfg := toolsCfg.DeepCopy()

	// Save .cderun.yaml
	cderunData, err := yaml.Marshal(snapshotCfg)
	if err != nil {
		return fmt.Errorf("failed to marshal cderun config: %w", err)
	}
	if err := fs.WriteFile(filepath.Join(snapshotDir, ".cderun.yaml"), cderunData, 0o600); err != nil {
		return fmt.Errorf("failed to write .cderun.yaml to snapshot: %w", err)
	}

	// Save .tools.yaml
	toolsData, err := yaml.Marshal(snapshotToolsCfg)
	if err != nil {
		return fmt.Errorf("failed to marshal tools config: %w", err)
	}
	if err := fs.WriteFile(filepath.Join(snapshotDir, ".tools.yaml"), toolsData, 0o600); err != nil {
		return fmt.Errorf("failed to write .tools.yaml to snapshot: %w", err)
	}

	return nil
}

func cleanupSnapshot(fs config.FileSystem, snapshotDir string) error {
	if snapshotDir == "" {
		return nil
	}
	return fs.RemoveAll(snapshotDir)
}

// mountInfoReader is an interface for reading mount information (e.g., from /proc/self/mountinfo).
type mountInfoReader interface {
	ReadMountInfo(fs config.FileSystem) ([]byte, error)
}

// realMountInfoReader reads from /proc/self/mountinfo.
type realMountInfoReader struct{}

func (realMountInfoReader) ReadMountInfo(fs config.FileSystem) ([]byte, error) {
	return fs.ReadFile("/proc/self/mountinfo")
}

var defaultMountInfoReader mountInfoReader = realMountInfoReader{}

// fallbackSnapshotBaseDir holds the execution snapshot whenever the temp directory
// reported by the environment cannot be used.
const fallbackSnapshotBaseDir = "/tmp"

// resolveSnapshotBaseDir picks the directory that will hold the execution snapshot.
//
// On the Base Host the temp directory reported by the environment is honored, because
// the snapshot path is handed to the container runtime as a bind mount source. On macOS
// the per-user directory in TMPDIR is shared with the runtime VM, while /tmp is not.
//
// Inside a container the value is normalized to /tmp instead. Images and package managers
// point TMPDIR at locations such as /root/tmp or node_modules/.tmp, which do not
// reverse-resolve to a usable Base Host path and make the nested bind mount fail.
// A relative TMPDIR is normalized at any level, since it would otherwise place the
// snapshot under the current working directory.
func resolveSnapshotBaseDir(fs config.FileSystem, globalCfg *config.CDERunConfig) string {
	baseTempDir := fs.TempDir()
	if !isRealFileSystem(fs) {
		return baseTempDir
	}
	if isNestedExecutionHost(globalCfg) || !filepath.IsAbs(baseTempDir) {
		return fallbackSnapshotBaseDir
	}
	return baseTempDir
}

// isNestedExecutionHost reports whether this process already runs inside a
// cderun-managed container (Level 1 or deeper) rather than on the Base Host.
func isNestedExecutionHost(globalCfg *config.CDERunConfig) bool {
	return globalCfg != nil && globalCfg.HostContext != nil && globalCfg.HostContext.Level > 0
}

func isRealFileSystem(fs config.FileSystem) bool {
	switch fs.(type) {
	case config.RealFileSystem, *config.RealFileSystem:
		return true
	default:
		return false
	}
}

func nextField(s string) (field string, rest string) {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	if start >= len(s) {
		return "", ""
	}
	end := start
	for end < len(s) && s[end] != ' ' && s[end] != '\t' {
		end++
	}
	return s[start:end], s[end:]
}

func discoverOverlayUpperDir(fs config.FileSystem, reader mountInfoReader) (string, error) {
	if reader == nil {
		reader = defaultMountInfoReader
	}
	data, err := reader.ReadMountInfo(fs)
	if err != nil {
		return "", err
	}

	remainingLines := string(data)
	for len(remainingLines) > 0 {
		var line string
		if idx := strings.IndexByte(remainingLines, '\n'); idx >= 0 {
			line = remainingLines[:idx]
			remainingLines = remainingLines[idx+1:]
		} else {
			line = remainingLines
			remainingLines = ""
		}
		if line == "" {
			continue
		}

		fieldIdx := 0
		sepIdx := -1
		var fsType string
		var lastField string
		curr := line
		isRoot := false

		for {
			var f string
			f, curr = nextField(curr)
			if f == "" {
				break
			}
			if fieldIdx == 4 {
				if f == "/" {
					isRoot = true
				} else {
					break
				}
			}
			if isRoot {
				if f == "-" {
					if sepIdx == -1 {
						sepIdx = fieldIdx
					}
				} else if sepIdx != -1 && fieldIdx == sepIdx+1 {
					fsType = f
					if fsType != "overlay" {
						break
					}
				}
			}
			lastField = f
			fieldIdx++
		}

		if !isRoot || fsType != "overlay" || sepIdx == -1 || fieldIdx <= sepIdx+3 {
			continue
		}

		sbOptions := lastField
		remainingOpts := sbOptions
		for len(remainingOpts) > 0 {
			var opt string
			if idx := strings.IndexByte(remainingOpts, ','); idx >= 0 {
				opt = remainingOpts[:idx]
				remainingOpts = remainingOpts[idx+1:]
			} else {
				opt = remainingOpts
				remainingOpts = ""
			}
			if after, ok := strings.CutPrefix(opt, "upperdir="); ok {
				return after, nil
			}
		}
	}

	return "", nil
}
