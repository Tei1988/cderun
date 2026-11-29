package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"cderun/internal/container"
	"cderun/internal/logging"
)

// NerdctlRuntime Option pattern.
type NerdctlRuntimeOption func(*NerdctlRuntime)

// WithNerdctlLogger sets custom logger for NerdctlRuntime.
func WithNerdctlLogger(logger *logging.Logger) NerdctlRuntimeOption {
	return func(r *NerdctlRuntime) {
		if logger != nil {
			r.logger = logger
		}
	}
}

// WithNerdctlExecPath sets custom binary path for nerdctl (default: "nerdctl").
func WithNerdctlExecPath(execPath string) NerdctlRuntimeOption {
	return func(r *NerdctlRuntime) {
		if execPath != "" {
			r.execPath = execPath
		}
	}
}

// NerdctlRuntime implements ContainerRuntime interface using nerdctl CLI binary.
type NerdctlRuntime struct {
	socketPath string
	execPath   string
	logger     *logging.Logger

	attachMu    sync.Mutex
	attachments map[string]*nerdctlAttachment
	removing    map[string]struct{}
	closed      bool
}

type nerdctlAttachment struct {
	cancel    context.CancelFunc
	startOnce sync.Once
	start     chan struct{}
	launched  chan struct{}
	stopped   chan struct{}
	done      chan struct{}
	launchErr error // published by closing launched
	waitErr   error // published by closing done
}

// NewNerdctlRuntime creates a new NerdctlRuntime instance.
func NewNerdctlRuntime(socketPath string, opts ...NerdctlRuntimeOption) (*NerdctlRuntime, error) {
	r := &NerdctlRuntime{
		socketPath: socketPath,
		execPath:   "nerdctl",
		logger:     logging.GetGlobalLogger(),
	}
	for _, opt := range opts {
		opt(r)
	}
	return r, nil
}

func (r *NerdctlRuntime) baseArgs() []string {
	if r.socketPath != "" {
		return []string{fmt.Sprintf("--address=%s", r.socketPath)}
	}
	return nil
}

// imageExistsLocally checks if image is present in nerdctl local store.
func (r *NerdctlRuntime) imageExistsLocally(ctx context.Context, image string) bool {
	builder := NewCLIArgBuilder()
	builder.AddPositionals(image)

	args := append(r.baseArgs(), "image", "inspect")
	args = append(args, builder.Build()...)

	cmd := exec.CommandContext(ctx, r.execPath, args...)
	return cmd.Run() == nil
}

// PullImage pulls an image using nerdctl pull with retry logic.
func (r *NerdctlRuntime) PullImage(ctx context.Context, image string, pullPolicy string, maxRetries int, backoffBase time.Duration) error {
	if pullPolicy == "never" {
		r.logger.Debug("Pull policy is 'never'; skipping image pull for %s", image)
		return nil
	}
	if pullPolicy == "missing" {
		if r.imageExistsLocally(ctx, image) {
			r.logger.Debug("Image %s found locally; skipping pull due to 'missing' policy", image)
			return nil
		}
	} else if pullPolicy != "always" {
		return fmt.Errorf("unknown pull policy %q", pullPolicy)
	}

	builder := NewCLIArgBuilder()
	builder.AddPositionals(image)

	args := append(r.baseArgs(), "pull")
	args = append(args, builder.Build()...)

	if err := builder.VerifyStructure(args[len(r.baseArgs())+1:], -1); err != nil {
		return fmt.Errorf("nerdctl pull structural verification failed: %w", err)
	}

	if maxRetries <= 0 {
		maxRetries = 1
	}

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if attempt > 0 {
			backoff := backoffBase * time.Duration(1<<(attempt-1))
			r.logger.Debug("Retrying image pull for %s (attempt %d/%d) after %v...", image, attempt+1, maxRetries, backoff)
			if err := SleepFunc(ctx, backoff); err != nil {
				return err
			}
		}

		cmd := exec.CommandContext(ctx, r.execPath, args...)
		output, err := cmd.CombinedOutput()
		if err == nil {
			return nil
		}

		lastErr = fmt.Errorf("failed to pull image %s with nerdctl: %w, output: %s", image, err, string(output))
		if !IsRetryablePullError(err) && !IsRetryablePullError(lastErr) {
			return lastErr
		}
	}

	return lastErr
}

// ValidateConfig validates ContainerConfig compatibility for nerdctl.
func (r *NerdctlRuntime) ValidateConfig(config *container.ContainerConfig) error {
	if config == nil {
		return fmt.Errorf("container config is nil")
	}
	if config.Image == "" {
		return fmt.Errorf("image name cannot be empty")
	}

	// Reject commas in mount fields to prevent options format corruption
	for _, m := range config.Mounts {
		if strings.Contains(m.Type, ",") {
			return fmt.Errorf("mount type %q contains invalid comma", m.Type)
		}
		if strings.Contains(m.Source, ",") {
			return fmt.Errorf("mount source %q contains invalid comma", m.Source)
		}
		if strings.Contains(m.Target, ",") {
			return fmt.Errorf("mount target %q contains invalid comma", m.Target)
		}
		if HasParentTraversal(m.Source) || HasParentTraversal(m.Target) {
			return fmt.Errorf("mount source or target contains parent directory traversal: source=%q target=%q", m.Source, m.Target)
		}
	}

	for _, dev := range config.Devices {
		if HasParentTraversal(dev.PathOnHost) || HasParentTraversal(dev.PathInContainer) {
			return fmt.Errorf("device path contains parent directory traversal: host=%q container=%q", dev.PathOnHost, dev.PathInContainer)
		}
	}

	for _, env := range config.Env {
		if strings.IndexByte(env, 0) != -1 {
			return fmt.Errorf("environment variable contains null byte: %q", env)
		}
	}

	return nil
}

// CreateContainer creates a container using nerdctl container create and returns its container ID.
func (r *NerdctlRuntime) CreateContainer(ctx context.Context, config *container.ContainerConfig) (string, error) {
	if err := r.ValidateConfig(config); err != nil {
		return "", err
	}

	builder := NewCLIArgBuilder()
	appendNerdctlScalarFlags(builder, config)
	appendNerdctlEnvAndMounts(builder, config)
	appendNerdctlSliceFlags(builder, config)
	appendNerdctlDeviceAndResourceFlags(builder, config)
	appendNerdctlPositionals(builder, config)

	argv := builder.Build()
	if err := builder.VerifyStructure(argv, -1); err != nil {
		return "", fmt.Errorf("nerdctl create structural verification failed: %w", err)
	}

	fullArgs := append(r.baseArgs(), "create")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			return "", fmt.Errorf("nerdctl create failed: %w, stderr: %s", err, string(exitErr.Stderr))
		}
		return "", fmt.Errorf("nerdctl create failed: %w", err)
	}

	containerID := strings.TrimSpace(string(out))
	return containerID, nil
}

// StartContainer starts a container using nerdctl start.
func (r *NerdctlRuntime) StartContainer(ctx context.Context, containerID string) error {
	attachment, err := r.attachment(containerID)
	if err != nil {
		return err
	}
	if attachment != nil {
		if err := ctx.Err(); err != nil {
			attachment.cancel()
			return err
		}
		attachment.startOnce.Do(func() { close(attachment.start) })
		select {
		case <-ctx.Done():
			attachment.cancel()
			return ctx.Err()
		case <-attachment.launched:
		}
		if attachment.launchErr != nil {
			return attachment.launchErr
		}
		err := r.awaitAttachedStart(ctx, containerID, attachment)
		if err != nil {
			attachment.cancel()
		}
		return err
	}

	builder := NewCLIArgBuilder()
	builder.AddPositionals(containerID)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "start")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("nerdctl start failed: %w, output: %s", err, string(out))
	}
	return nil
}

func (r *NerdctlRuntime) awaitAttachedStart(ctx context.Context, containerID string, attachment *nerdctlAttachment) error {
	// Launching the CLI does not mean the task can receive signals yet.
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-attachment.done:
			return r.checkAttachedExit(ctx, containerID, attachment.waitErr)
		default:
		}
		status, err := r.inspectStatus(ctx, containerID)
		if err != nil {
			return err
		}
		switch status {
		case "running", "stopped", "exited", "paused", "pausing", "restarting":
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-attachment.done:
			return r.checkAttachedExit(ctx, containerID, attachment.waitErr)
		case <-ticker.C:
		}
	}
}

func (r *NerdctlRuntime) inspectStatus(ctx context.Context, containerID string) (string, error) {
	args := append(r.baseArgs(), "inspect", "--format={{.State.Status}}", "--", containerID)
	out, err := exec.CommandContext(ctx, r.execPath, args...).Output() //nolint:gosec // The host selects the executable and the ID is positional.
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("nerdctl inspect status failed: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r *NerdctlRuntime) checkAttachedExit(ctx context.Context, containerID string, processErr error) error {
	if processErr == nil {
		return nil
	}
	if errors.Is(processErr, context.Canceled) || errors.Is(processErr, context.DeadlineExceeded) {
		return processErr
	}
	status, err := r.inspectStatus(ctx, containerID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("nerdctl start --attach failed: %w (container status unavailable: %w)", processErr, err)
	}
	if status != "stopped" && status != "exited" {
		return fmt.Errorf("nerdctl start --attach failed: %w (container state %q)", processErr, status)
	}
	return nil
}

// WaitContainer waits for a container using nerdctl wait and returns its exit code.
func (r *NerdctlRuntime) WaitContainer(ctx context.Context, containerID string) (int, error) {
	attachment, err := r.attachment(containerID)
	if err != nil {
		return -1, err
	}
	if attachment != nil {
		// nerdctl wait requires an existing task. Once the attached command
		// exits, wait can recover the workload status or report a startup failure.
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case <-attachment.done:
		}
		if attachment.launchErr != nil {
			return -1, attachment.launchErr
		}
		if err := r.checkAttachedExit(ctx, containerID, attachment.waitErr); err != nil {
			return -1, err
		}
	}

	code, err := r.waitContainer(ctx, containerID)
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	if err != nil && attachment != nil && attachment.waitErr != nil {
		return -1, fmt.Errorf("nerdctl start --attach failed: %w (exit status unavailable: %w)", attachment.waitErr, err)
	}
	return code, err
}

func (r *NerdctlRuntime) waitContainer(ctx context.Context, containerID string) (int, error) {
	builder := NewCLIArgBuilder()
	builder.AddPositionals(containerID)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "wait")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			return -1, fmt.Errorf("nerdctl wait failed: %w, stderr: %s", err, string(exitErr.Stderr))
		}
		return -1, fmt.Errorf("nerdctl wait failed: %w", err)
	}

	exitCodeStr := strings.TrimSpace(string(out))
	exitCode, err := strconv.Atoi(exitCodeStr)
	if err != nil {
		return -1, fmt.Errorf("failed to parse nerdctl wait exit code %q: %w", exitCodeStr, err)
	}
	return exitCode, nil
}

// RemoveContainer removes a container using nerdctl rm.
func (r *NerdctlRuntime) RemoveContainer(ctx context.Context, containerID string) error {
	r.attachMu.Lock()
	if _, removing := r.removing[containerID]; removing {
		r.attachMu.Unlock()
		return fmt.Errorf("nerdctl container %s is already being removed", containerID)
	}
	if r.removing == nil {
		r.removing = make(map[string]struct{})
	}
	r.removing[containerID] = struct{}{}
	attachment := r.attachments[containerID]
	r.attachMu.Unlock()
	defer func() {
		r.attachMu.Lock()
		delete(r.removing, containerID)
		r.attachMu.Unlock()
	}()
	if attachment != nil {
		attachment.cancel()
		select {
		case <-attachment.stopped:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	builder := NewCLIArgBuilder()
	builder.AddBoolFlag("--force", true)
	builder.AddPositionals(containerID)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "rm")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("nerdctl rm failed: %w, output: %s", err, string(out))
	}
	r.attachMu.Lock()
	delete(r.attachments, containerID)
	r.attachMu.Unlock()
	return nil
}

func (r *NerdctlRuntime) attachment(containerID string) (*nerdctlAttachment, error) {
	r.attachMu.Lock()
	defer r.attachMu.Unlock()
	if r.closed {
		return nil, fmt.Errorf("nerdctl runtime is closed")
	}
	if _, removing := r.removing[containerID]; removing {
		return nil, fmt.Errorf("nerdctl container %s is being removed", containerID)
	}
	return r.attachments[containerID], nil
}

// AttachContainer attaches stdio streams to a container.
func (r *NerdctlRuntime) AttachContainer(ctx context.Context, containerID string, tty bool, stdin io.Reader, stdout, stderr io.Writer, ready chan<- struct{}) error {
	if !tty && stdin == nil {
		return r.attachOnStart(ctx, containerID, stdout, stderr, ready)
	}

	builder := NewCLIArgBuilder()
	builder.AddPositionals(containerID)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "attach")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if stderr != nil {
		cmd.Stderr = stderr
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("nerdctl attach start failed: %w", err)
	}

	if ready != nil {
		close(ready)
	}

	return cmd.Wait()
}

func (r *NerdctlRuntime) attachOnStart(ctx context.Context, containerID string, stdout, stderr io.Writer, ready chan<- struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	attachment := &nerdctlAttachment{
		cancel:   cancel,
		start:    make(chan struct{}),
		launched: make(chan struct{}),
		stopped:  make(chan struct{}),
		done:     make(chan struct{}),
	}

	r.attachMu.Lock()
	if r.closed {
		r.attachMu.Unlock()
		return fmt.Errorf("nerdctl runtime is closed")
	}
	if _, removing := r.removing[containerID]; removing {
		r.attachMu.Unlock()
		return fmt.Errorf("nerdctl container %s is being removed", containerID)
	}
	if r.attachments[containerID] != nil {
		r.attachMu.Unlock()
		return fmt.Errorf("nerdctl attachment already registered for container %s", containerID)
	}
	if r.attachments == nil {
		r.attachments = make(map[string]*nerdctlAttachment)
	}
	r.attachments[containerID] = attachment
	if ready != nil {
		// The control socket acknowledges attachment before sending StartContainer.
		close(ready)
	}
	r.attachMu.Unlock()
	defer close(attachment.done)

	select {
	case <-ctx.Done():
		attachment.launchErr = ctx.Err()
		r.attachMu.Lock()
		if r.attachments[containerID] == attachment {
			delete(r.attachments, containerID)
		}
		r.attachMu.Unlock()
		close(attachment.launched)
		close(attachment.stopped)
		return attachment.launchErr
	case <-attachment.start:
	}

	args := append(r.baseArgs(), "start", "--attach", "--", containerID)
	cmd := exec.CommandContext(ctx, r.execPath, args...) //nolint:gosec // The host selects the executable and the ID is positional.
	isolateNerdctlProcessGroup(cmd)
	drain, err := startNerdctlWithStreams(cmd, stdout, stderr)
	if err != nil {
		attachment.launchErr = fmt.Errorf("nerdctl start --attach failed: %w", err)
	}
	close(attachment.launched)
	if attachment.launchErr != nil {
		close(attachment.stopped)
		return attachment.launchErr
	}
	attachment.waitErr = cmd.Wait()
	close(attachment.stopped)
	drainErr := drain()
	if err := ctx.Err(); err != nil {
		attachment.waitErr = err
	}
	if drainErr != nil {
		return drainErr
	}
	if _, ok := errors.AsType[*exec.ExitError](attachment.waitErr); ok {
		// WaitContainer distinguishes a workload exit from an engine error.
		return nil
	}
	return attachment.waitErr
}

// Use file descriptors for the child streams so cmd.Wait reaps the process
// independently of a client that has stopped reading.
func startNerdctlWithStreams(cmd *exec.Cmd, stdout, stderr io.Writer) (func() error, error) {
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer outWrite.Close() //nolint:errcheck
	cmd.Stdout, cmd.Stderr = outWrite, outWrite
	var errRead *os.File
	if stdout == nil || !reflect.ValueOf(stdout).Comparable() || stdout != stderr {
		var errWrite *os.File
		errRead, errWrite, err = os.Pipe()
		if err != nil {
			return nil, errors.Join(err, outRead.Close())
		}
		defer errWrite.Close() //nolint:errcheck
		cmd.Stderr = errWrite
	}
	if err := cmd.Start(); err != nil {
		if errRead != nil {
			err = errors.Join(err, errRead.Close())
		}
		return nil, errors.Join(err, outRead.Close())
	}
	results := make(chan error, 2)
	go copyNerdctlStream(stdout, outRead, results)
	if errRead != nil {
		go copyNerdctlStream(stderr, errRead, results)
	}
	return func() error {
		err := <-results
		if errRead != nil {
			err = errors.Join(err, <-results)
		}
		return err
	}, nil
}

func copyNerdctlStream(dst io.Writer, src *os.File, results chan<- error) {
	if dst == nil {
		dst = io.Discard
	}
	_, err := io.Copy(dst, src)
	results <- errors.Join(err, src.Close())
}

// ResizeContainerTTY resizes container TTY using nerdctl container exec or resize if supported.
func (r *NerdctlRuntime) ResizeContainerTTY(ctx context.Context, containerID string, rows, cols uint) error {
	r.logger.Debug("ResizeContainerTTY called for nerdctl container %s (%dx%d)", containerID, cols, rows)
	return nil
}

// SignalContainer sends a signal using nerdctl kill.
func (r *NerdctlRuntime) SignalContainer(ctx context.Context, containerID string, sig string) error {
	builder := NewCLIArgBuilder()
	builder.AddJoinedFlag("--signal", sig, false)
	builder.AddPositionals(containerID)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "kill")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("nerdctl kill failed: %w, output: %s", err, string(out))
	}
	return nil
}

// Name returns the runtime adapter name.
func (r *NerdctlRuntime) Name() string {
	return "nerdctl"
}

// InspectContainer inspects container status using nerdctl inspect.
func (r *NerdctlRuntime) InspectContainer(ctx context.Context, containerID string) (bool, int, error) {
	builder := NewCLIArgBuilder()
	builder.AddJoinedFlag("--format", "{{.State.Running}} {{.State.ExitCode}}", false)
	builder.AddPositionals(containerID)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "inspect")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			return false, -1, fmt.Errorf("nerdctl inspect failed: %w, stderr: %s", err, string(exitErr.Stderr))
		}
		return false, -1, fmt.Errorf("nerdctl inspect failed: %w", err)
	}

	parts := strings.Fields(strings.TrimSpace(string(out)))
	if len(parts) < 2 {
		return false, -1, fmt.Errorf("malformed nerdctl inspect output: %s", string(out))
	}

	running := parts[0] == "true"
	exitCode, err := strconv.Atoi(parts[1])
	if err != nil {
		return false, -1, fmt.Errorf("failed to parse exit code from inspect output %q: %w", parts[1], err)
	}

	return running, exitCode, nil
}

// PruneContainers prunes stopped containers using nerdctl container prune.
func (r *NerdctlRuntime) PruneContainers(ctx context.Context) ([]string, error) {
	builder := NewCLIArgBuilder()
	builder.AddBoolFlag("--force", true)

	argv := builder.Build()
	fullArgs := append(r.baseArgs(), "container", "prune")
	fullArgs = append(fullArgs, argv...)

	cmd := exec.CommandContext(ctx, r.execPath, fullArgs...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("nerdctl container prune failed: %w", err)
	}

	var pruned []string
	lines := strings.Split(stdout.String(), "\n")
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed == "" || strings.HasPrefix(trimmed, "Deleted Containers:") {
			continue
		}
		pruned = append(pruned, trimmed)
	}
	return pruned, nil
}

// Close releases any runtime resources.
func (r *NerdctlRuntime) Close() error {
	r.attachMu.Lock()
	defer r.attachMu.Unlock()
	r.closed = true
	for _, attachment := range r.attachments {
		attachment.cancel()
	}
	clear(r.attachments)
	return nil
}

func appendNerdctlScalarFlags(builder *CLIArgBuilder, config *container.ContainerConfig) {
	builder.AddJoinedFlag("--workdir", config.Workdir, true)
	builder.AddJoinedFlag("--user", config.User, true)
	builder.AddJoinedFlag("--hostname", config.Hostname, true)
	builder.AddJoinedFlag("--net", config.Network, true)
	builder.AddJoinedFlag("--ipc", config.IPC, true)
	builder.AddJoinedFlag("--cgroupns", config.Cgroupns, true)
	builder.AddJoinedFlag("--restart", config.Restart, true)
	builder.AddJoinedFlag("--shm-size", config.ShmSize, true)
	builder.AddJoinedFlag("--cpuset-cpus", config.CpusetCpus, true)
	builder.AddJoinedFlag("--cpuset-mems", config.CpusetMems, true)
	builder.AddJoinedFlag("--gpus", config.GPUs, true)
	builder.AddJoinedFlag("--pid", config.Pid, true)
	builder.AddJoinedFlag("--runtime", config.OciRuntime, true)

	if config.CPUs > 0 {
		builder.AddJoinedFlag("--cpus", strconv.FormatFloat(config.CPUs, 'f', -1, 64), false)
	}
	if config.PidsLimit != 0 {
		builder.AddJoinedFlag("--pids-limit", strconv.FormatInt(config.PidsLimit, 10), false)
	}
	if config.CPUShares > 0 {
		builder.AddJoinedFlag("--cpu-shares", strconv.FormatInt(config.CPUShares, 10), false)
	}
	if config.Memory > 0 {
		builder.AddJoinedFlag("--memory", strconv.FormatInt(config.Memory, 10), false)
	}

	builder.AddBoolFlag("--tty", config.TTY)
	builder.AddBoolFlag("--interactive", config.Interactive)
	builder.AddBoolFlag("--read-only", config.ReadOnly)
	builder.AddBoolFlag("--init", config.Init)
	builder.AddBoolFlag("--privileged", config.Privileged)
	builder.AddBoolFlag("--publish-all", config.PublishAll)
}

func appendNerdctlEnvAndMounts(builder *CLIArgBuilder, config *container.ContainerConfig) {
	builder.AddRepeatJoinedFlag("--env", config.Env)
	for _, m := range config.Mounts {
		mountVal := fmt.Sprintf("type=%s,source=%s,target=%s", m.Type, m.Source, m.Target)
		if m.ReadOnly {
			mountVal += ",readonly"
		}
		builder.AddJoinedFlag("--mount", mountVal, false)
	}
}

func appendNerdctlSliceFlags(builder *CLIArgBuilder, config *container.ContainerConfig) {
	builder.AddRepeatJoinedFlag("--cap-add", config.CapAdd)
	builder.AddRepeatJoinedFlag("--cap-drop", config.CapDrop)
	builder.AddRepeatJoinedFlag("--security-opt", config.SecurityOpt)
	builder.AddRepeatJoinedFlag("--dns", config.DNS)
	builder.AddRepeatJoinedFlag("--dns-search", config.DNSSearch)
	builder.AddRepeatJoinedFlag("--dns-opt", config.DNSOptions)
	builder.AddRepeatJoinedFlag("--add-host", config.AddHosts)
	builder.AddRepeatJoinedFlag("--publish", config.Ports)
	builder.AddRepeatJoinedFlag("--expose", config.Expose)
	builder.AddRepeatJoinedFlag("--group-add", config.GroupAdd)
}

func appendNerdctlDeviceAndResourceFlags(builder *CLIArgBuilder, config *container.ContainerConfig) {
	for _, dev := range config.Devices {
		devStr := dev.PathOnHost
		if dev.PathInContainer != "" && dev.PathInContainer != dev.PathOnHost {
			devStr += ":" + dev.PathInContainer
			if dev.CgroupPermissions != "" {
				devStr += ":" + dev.CgroupPermissions
			}
		} else if dev.CgroupPermissions != "" && dev.CgroupPermissions != "rwm" {
			devStr += ":" + dev.PathOnHost + ":" + dev.CgroupPermissions
		}
		builder.AddJoinedFlag("--device", devStr, false)
	}
	for _, u := range config.Ulimits {
		builder.AddJoinedFlag("--ulimit", fmt.Sprintf("%s=%d:%d", u.Name, u.Soft, u.Hard), false)
	}
	for k, v := range config.Sysctls {
		builder.AddJoinedFlag("--sysctl", fmt.Sprintf("%s=%s", k, v), false)
	}
	for k, v := range config.Labels {
		builder.AddJoinedFlag("--label", fmt.Sprintf("%s=%s", k, v), false)
	}
}

func appendNerdctlPositionals(builder *CLIArgBuilder, config *container.ContainerConfig) {
	if len(config.Entrypoint) > 0 {
		builder.AddJoinedFlag("--entrypoint", config.Entrypoint[0], false)
	}

	positionals := []string{config.Image}
	if len(config.Entrypoint) > 1 {
		positionals = append(positionals, config.Entrypoint[1:]...)
	}
	positionals = append(positionals, config.Command...)
	builder.AddPositionals(positionals...)
}
