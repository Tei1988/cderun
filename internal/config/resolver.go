package config

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"cderun/internal/container"
	"cderun/internal/logging"
)

// ResolvedConfig contains the final values after resolution.
type ResolvedConfig struct {
	HostContext     *HostContext
	Image           string
	TTY             bool
	Interactive     bool
	Network         string
	Remove          bool
	ReadOnly        bool
	Init            bool
	Mounts          []container.Mount
	Env             []string
	Workdir         string
	User            string
	Engine          string
	Runtime         string
	SocketPath      string
	MountSocket     bool
	MountSocketPath string
	MountCderun       bool
	MountCderunPath   string
	MountCderunSocket bool
	MountTools        []string
	MountAllTools   bool
	DryRun          bool
	DryRunFormat    string
	Diagnosis       bool
	DiagnosisFormat string
	PrefetchAll     bool
	Prefetch        string
	Prune           bool
	LogLevel        string
	LogFormat       string
	LogTimestamp    bool
	StrictEnv       bool
	HangTimeout     time.Duration

	// Docker-compatible flags
	Ports           []string
	PublishAll      bool
	Expose          []string
	Hostname        string
	DNS             []string
	AddHosts        []string
	Privileged      bool
	Pid             string
	ShmSize         string
	CapAdd          []string
	CapDrop         []string
	Entrypoint      []string
	Pull            string
	PullMaxRetries  int
	PullBackoffBase time.Duration
	Memory          int64
	CPUs            float64
	Devices         []container.DeviceMapping
	SensitiveEnv    []string
	GroupAdd        []string
	Ulimits         []container.Ulimit
	Sysctls         map[string]string
	IPC             string
	SecurityOpt     []string
	DNSSearch       []string
	DNSOptions      []string
	GPUs            string
	Cgroupns        string
	PidsLimit       int
	CPUShares       int
	CpusetCpus      string
	CpusetMems      string
	Restart         string
	OciRuntime      string
}

// Resolve combines CLI flags, environment variables, tool-specific config, and global defaults.
func Resolve(subcommand string, cli *CLIOptions, tools ToolsConfig, global *CDERunConfig) (*ResolvedConfig, error) {
	return ResolveWithFS(subcommand, cli, tools, global, RealFileSystem{})
}



var (
	cliType              = reflect.TypeFor[CLIOptions]()
	resType              = reflect.TypeFor[ResolvedConfig]()
	fieldInfo            map[string]optionFields
	expectedFieldIndices map[string]optionFields
	fieldOnce            sync.Once
	inTest               bool

	autoDetectMu           sync.RWMutex
	autoDetectedRuntime    string
	autoDetectedSocketPath string
)

type optionFields struct {
	targetIdx int
	p1ValIdx  int
	p2ValIdx  int
}

func initFieldInfo() {
	fieldInfo = make(map[string]optionFields)
	expectedFieldIndices = make(map[string]optionFields)

	process := func(name, fieldName string) optionFields {
		if fieldName == "" {
			fieldName = PascalCase(name)
		}

		targetField, ok := resType.FieldByName(fieldName)
		if !ok {
			return optionFields{p1ValIdx: -1, p2ValIdx: -1, targetIdx: -1}
		}

		info := optionFields{
			targetIdx: targetField.Index[0],
			p1ValIdx:  -1,
			p2ValIdx:  -1,
		}

		p1ValName := "Cderun" + fieldName
		p2ValName := fieldName

		if f, ok := cliType.FieldByName(p1ValName); ok {
			info.p1ValIdx = f.Index[0]
		}
		if f, ok := cliType.FieldByName(p2ValName); ok {
			info.p2ValIdx = f.Index[0]
		}

		if info.p1ValIdx != -1 && info.p2ValIdx != -1 {
			fieldInfo[name] = info
			expectedFieldIndices[name] = info
		}
		return info
	}

	for i := range StringOptions {
		StringOptions[i].info = process(StringOptions[i].Name, StringOptions[i].FieldName)
	}
	for i := range BoolOptions {
		BoolOptions[i].info = process(BoolOptions[i].Name, BoolOptions[i].FieldName)
	}
	for i := range IntOptions {
		IntOptions[i].info = process(IntOptions[i].Name, IntOptions[i].FieldName)
	}
	for i := range Float64Options {
		Float64Options[i].info = process(Float64Options[i].Name, Float64Options[i].FieldName)
	}
	for i := range StringSliceOptions {
		StringSliceOptions[i].info = process(StringSliceOptions[i].Name, StringSliceOptions[i].FieldName)
	}
}





type resolver struct {
	subcommand string
	cli        *CLIOptions
	tools      ToolsConfig
	tool       ToolConfig
	toolExists bool
	global     *CDERunConfig
	fs         FileSystem
	r          *ExpressionResolver
	res        *ResolvedConfig
	pwd        string
	cliVal     reflect.Value
	resVal     reflect.Value
}

func (rv *resolver) getWd() (string, error) {
	if rv.pwd != "" {
		return rv.pwd, nil
	}
	wd, err := rv.fs.Getwd()
	if err != nil {
		return "", err
	}
	rv.pwd = wd
	return rv.pwd, nil
}

func (rv *resolver) getCliVal() reflect.Value {
	if !rv.cliVal.IsValid() {
		rv.cliVal = reflect.ValueOf(rv.cli).Elem()
	}
	return rv.cliVal
}

func (rv *resolver) getResVal() reflect.Value {
	if !rv.resVal.IsValid() {
		rv.resVal = reflect.ValueOf(rv.res).Elem()
	}
	return rv.resVal
}

func (rv *resolver) extractIntValue(v reflect.Value, set bool) (int, bool) {
	if !set || !v.IsValid() {
		return 0, false
	}
	k := v.Kind()
	if k >= reflect.Int && k <= reflect.Int64 {
		return int(v.Int()), true
	}
	return 0, false
}

func (rv *resolver) extractFloatValue(v reflect.Value, set bool) (float64, bool) {
	if !set || !v.IsValid() {
		return 0.0, false
	}
	k := v.Kind()
	if k == reflect.Float32 || k == reflect.Float64 {
		return v.Float(), true
	}
	return 0.0, false
}

func (rv *resolver) extractStringSliceValue(v reflect.Value, set bool) ([]string, bool) {
	if !set || !v.IsValid() {
		return nil, false
	}
	if val, ok := v.Interface().([]string); ok {
		return val, true
	}
	return nil, false
}

func (rv *resolver) getR() (*ExpressionResolver, error) {
	if rv.r == nil {
		var hostCtx *HostContext
		if rv.global != nil {
			hostCtx = rv.global.HostContext
		}
		r, err := NewExpressionResolverWithFS(hostCtx, rv.fs)
		if err != nil {
			return nil, fmt.Errorf("failed to create expression resolver: %w", err)
		}
		rv.r = r
	}
	return rv.r, nil
}

func (rv *resolver) hasPathToResolve(p1Set bool, p1Val string, p2Set bool, p2Val string, envKey string, tGetter func(ToolConfig) ConfigPath, gGetter func(*CDERunConfig) ConfigPath, fallback string) bool {
	if p1Set {
		return p1Val != ""
	}
	if p2Set {
		return p2Val != ""
	}
	if envKey == "CDERUN_MOUNT_SOCKET_PATH" {
		if env := rv.fs.Getenv("CDERUN_MOUNT_CDERUN_SOCKET_PATH"); env != "" {
			return true
		}
	}
	if envKey != "" {
		if env := rv.fs.Getenv(envKey); env != "" {
			return true
		}
	}
	if rv.toolExists && tGetter != nil {
		if t := tGetter(rv.tool); !t.IsEmpty() {
			return true
		}
	}
	if rv.global != nil && gGetter != nil {
		if g := gGetter(rv.global); !g.IsEmpty() {
			return true
		}
	}
	return fallback != ""
}

func (rv *resolver) resolvePathValue(name, envKey string, tGetter func(ToolConfig) ConfigPath, gGetter func(*CDERunConfig) ConfigPath, fallback string) (string, error) {
	var overrideSet, cliSet bool
	var overrideValStr, cliValStr string

	switch name {
	case "socket-path":
		overrideSet, overrideValStr = getPtrVal(rv.cli.CderunSocketPath)
		cliSet, cliValStr = getPtrVal(rv.cli.SocketPath)
	case "mount-socket-path":
		overrideSet, overrideValStr = getPtrVal(rv.cli.CderunMountSocketPath)
		cliSet, cliValStr = getPtrVal(rv.cli.MountSocketPath)
	case "mount-cderun-path":
		overrideSet, overrideValStr = getPtrVal(rv.cli.CderunMountCderunPath)
		cliSet, cliValStr = getPtrVal(rv.cli.MountCderunPath)
	default:
		return "", fmt.Errorf("unknown path option %q", name)
	}

	if !rv.hasPathToResolve(overrideSet, overrideValStr, cliSet, cliValStr, envKey, tGetter, gGetter, fallback) {
		return "", nil
	}

	// Find the winning raw path
	var raw string
	if overrideSet {
		raw = overrideValStr
	} else if cliSet {
		raw = cliValStr
	} else if envKey == "CDERUN_MOUNT_SOCKET_PATH" && rv.fs.Getenv("CDERUN_MOUNT_CDERUN_SOCKET_PATH") != "" {
		raw = rv.fs.Getenv("CDERUN_MOUNT_CDERUN_SOCKET_PATH")
	} else if env := rv.fs.Getenv(envKey); env != "" {
		raw = env
	} else {
		found := false
		if rv.tools != nil && tGetter != nil {
			if tool, ok := rv.tools[rv.subcommand]; ok {
				if t := tGetter(tool); !t.IsEmpty() {
					raw = t.Raw
					found = true
				}
			}
		}
		if !found && rv.global != nil && gGetter != nil {
			if g := gGetter(rv.global); !g.IsEmpty() {
				raw = g.Raw
				found = true
			}
		}
		if !found {
			raw = fallback
		}
	}

	var r *ExpressionResolver
	needResolver := strings.Contains(raw, "{{") || strings.HasPrefix(raw, "~")
	if !needResolver && rv.global != nil && rv.global.HostContext != nil && rv.global.HostContext.Level > 0 {
		needResolver = true
	}

	if needResolver {
		var err error
		r, err = rv.getR()
		if err != nil {
			return "", err
		}
	}

	var tools ToolsConfig
	var subcommand string
	if tGetter != nil {
		tools = rv.tools
		subcommand = rv.subcommand
	}

	return resolveConfigPath(
		overrideSet, overrideValStr,
		cliSet, cliValStr,
		envKey,
		subcommand, tools, tGetter,
		rv.global, gGetter,
		fallback,
		r,
		"path",
		rv.fs,
	)
}

















// ResolveWithFS combines CLI flags, environment variables, tool-specific config, and global defaults using the provided filesystem.
func ResolveWithFS(subcommand string, cli *CLIOptions, tools ToolsConfig, global *CDERunConfig, fs FileSystem) (*ResolvedConfig, error) {
	if cli == nil {
		cli = &CLIOptions{}
	}
	if subcommand != "" {
		if err := ValidateToolName(subcommand); err != nil {
			return nil, err
		}
	}
	if logging.TraceEnabled() {
		logging.Trace("Resolving configurations for tool: %s", subcommand)
	}

	wd, err := fs.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get current working directory: %w", err)
	}

	ensureRegistryMaps()

	var tool ToolConfig
	var toolExists bool
	if tools != nil && subcommand != "" {
		tool, toolExists = tools[subcommand]
	}

	res := &ResolvedConfig{}
	rv := &resolver{
		subcommand: subcommand,
		cli:        cli,
		tools:      tools,
		tool:       tool,
		toolExists: toolExists,
		global:     global,
		fs:         fs,
		pwd:        wd,
		r:          nil, // Lazily initialized
		res:        res,
	}

	if err := rv.resolveEarly(); err != nil {
		return nil, err
	}

	if err := rv.resolveStandardOptions(); err != nil {
		return nil, err
	}

	if err := rv.resolveComplexOptions(); err != nil {
		return nil, err
	}

	if err := rv.resolveRuntimeAndSocket(); err != nil {
		return nil, err
	}

	if err := rv.resolveTransitiveOptions(); err != nil {
		return nil, err
	}

	if err := rv.resolveCustomParsing(); err != nil {
		return nil, err
	}

	if err := rv.resolveOciRuntime(); err != nil {
		return nil, err
	}

	if err := rv.validateSecurity(); err != nil {
		return nil, err
	}

	return rv.res, nil
}

func needsResolver(raws []string, global *CDERunConfig) bool {
	if len(raws) == 0 {
		return false
	}
	if global != nil && global.HostContext != nil && global.HostContext.Level > 0 {
		return true
	}
	for _, raw := range raws {
		if strings.Contains(raw, "{{") || strings.HasPrefix(raw, "~") {
			return true
		}
	}
	return false
}

func (rv *resolver) getResolverIfNeeded(raws []string) (*ExpressionResolver, error) {
	if needsResolver(raws, rv.global) {
		return rv.getR()
	}
	return nil, nil
}

func (rv *resolver) resolveEarly() error {
	// Early resolution (Diagnosis & StrictEnv)
	// We call applyBoolOption directly which uses fast-paths.
	if opt, ok := GetBoolOption("diagnosis"); !ok {
		return fmt.Errorf("registry mismatch: early boolean option \"diagnosis\" not found")
	} else if err := rv.applyBoolOption(opt); err != nil {
		return err
	}

	if opt, ok := GetBoolOption("strict-env"); !ok {
		return fmt.Errorf("registry mismatch: early boolean option \"strict-env\" not found")
	} else if err := rv.applyBoolOption(opt); err != nil {
		return err
	}

	// Sensitive Env Resolution (needed for masking in debug logs during further resolution)
	{
		opt, ok := GetStringSliceOption("sensitive-env")
		if !ok {
			return fmt.Errorf("registry mismatch: early string slice option %q not found", "sensitive-env")
		}

		def := OptionDef[[]string]{
			EnvKey:       opt.EnvKey,
			ToolGetter:   opt.ToolGetter,
			GlobalGetter: opt.GlobalGetter,
		}

		vals := getWinningStringSlice(def, ",", rv.cli.CderunSensitiveEnv, rv.cli.SensitiveEnv, rv.tool, rv.toolExists, rv.global, rv.fs)
		rForSens, err := rv.resolveStringSliceOptionResolver(vals)
		if err != nil {
			return err
		}

		rv.res.SensitiveEnv = resolveStringSliceOptWithVals(vals, rForSens)
	}
	return nil
}

func (rv *resolver) resolveStandardOptions() error {
	// Registry-based options (String & Bool)

	for _, opt := range StringOptions {
		if opt.SkipResolution {
			continue
		}

		if err := rv.applyStringOption(opt); err != nil {
			return err
		}
	}

	if err := rv.resolveAndValidateImage(); err != nil {
		return err
	}

	// Remaining Boolean options
	for _, opt := range BoolOptions {
		// Skip early options already resolved in resolveEarly
		if opt.Name == "diagnosis" || opt.Name == "strict-env" {
			continue
		}
		// Skip transitive options handled in resolveTransitiveOptions
		if opt.Name == "mount-socket" || opt.Name == "mount-cderun" || opt.Name == "mount-cderun-socket" || opt.Name == "mount-all-tools" {
			continue
		}

		if err := rv.applyBoolOption(opt); err != nil {
			return err
		}
	}
	return nil
}

func (rv *resolver) validateToolImageMismatch() error {
	if !rv.toolExists || rv.tool.Image == "" {
		return nil
	}
	tool := rv.tool

	cliImage := ""
	if rv.cli.CderunImage != nil {
		cliImage = *rv.cli.CderunImage
	} else if rv.cli.Image != nil {
		cliImage = *rv.cli.Image
	} else if env := rv.fs.Getenv("CDERUN_IMAGE"); env != "" {
		cliImage = env
	}

	if cliImage == "" {
		return nil
	}

	var errCLI, errCfg error
	resolvedCLIImage := cliImage
	resolvedCfgImage := tool.Image

	if strings.Contains(cliImage, "{{") || strings.HasPrefix(cliImage, "~") {
		r, err := rv.getR()
		if err != nil {
			return err
		}
		resolvedCLIImage, errCLI = r.ResolveString(cliImage)
	}
	if strings.Contains(tool.Image, "{{") || strings.HasPrefix(tool.Image, "~") {
		r, err := rv.getR()
		if err != nil {
			return err
		}
		resolvedCfgImage, errCfg = r.ResolveString(tool.Image)
	}

	if errCLI == nil && errCfg == nil {
		if err := validateImageRegistryMatch(resolvedCLIImage, resolvedCfgImage); err != nil {
			return err
		}
	}
	return nil
}

func (rv *resolver) resolveAndValidateImage() error {
	if rv.res.Image == "" && rv.subcommand != "" && !rv.res.Diagnosis {
		return &ImageNotFoundError{Tool: rv.subcommand}
	}
	if rv.res.Image != "" {
		// Security validation before any further use (including logging)
		if err := validatePathChars(rv.res.Image); err != nil {
			return fmt.Errorf("security validation failed for image: %w", err)
		}

		// Registry mismatch validation: if image is provided via CLI/Env, ensure it matches tool config registry
		if err := rv.validateToolImageMismatch(); err != nil {
			return err
		}

		if logging.DebugEnabled() {
			logging.Debug("Resolved Image: %s", rv.res.Image)
		}
	}
	return nil
}

func (rv *resolver) resolveComplexOptions() error {
	if err := rv.resolveMountOptions(); err != nil {
		return err
	}
	if err := rv.resolveEnvOptions(); err != nil {
		return err
	}
	if err := rv.resolveUlimitOptions(); err != nil {
		return err
	}
	return rv.resolveSysctlOptions()
}

func (rv *resolver) resolveMountOptions() error {
	wd, err := rv.getWd()
	if err != nil {
		return err
	}
	mcs, err := pickConfigs(
		rv.cli.CderunMounts, rv.cli.Mounts, "CDERUN_MOUNT", ";", rv.tool, rv.toolExists,
		toolMountsGetter,
		rv.global, globalMountsGetter,
		func(s, src string) (MountConfig, error) {
			parsed, err := ParseMountFlag(s)
			if err != nil {
				switch src {
				case "override":
					return MountConfig{}, fmt.Errorf("invalid mount config (override): %w", err)
				case "env":
					return MountConfig{}, fmt.Errorf("invalid mount config in CDERUN_MOUNT: %w", err)
				default:
					return MountConfig{}, fmt.Errorf("invalid mount config: %w", err)
				}
			}
			parsed.SetBaseDir(wd)
			return parsed, nil
		},
		rv.fs,
	)
	if err != nil {
		return err
	}

	var rForMounts *ExpressionResolver
	if needsResolverForMounts(mcs, rv.global) {
		rForMounts, err = rv.getR()
		if err != nil {
			return err
		}
	}

	rv.res.Mounts, err = resolveMountsFromConfigs(mcs, rForMounts, rv.fs)
	return err
}

func (rv *resolver) resolveEnvOptions() error {
	var rForEnv *ExpressionResolver
	envs, err := pickStringConfigs(
		rv.cli.CderunEnv, rv.cli.Env, "CDERUN_ENV", ";", rv.tool, rv.toolExists,
		toolEnvGetter,
		rv.global, globalEnvGetter,
		rv.fs,
	)
	if err != nil {
		return err
	}

	hasEnvWithExpr := false
	for _, e := range envs {
		if strings.Contains(e, "{{") || strings.HasPrefix(e, "~") {
			hasEnvWithExpr = true
			break
		}
	}
	if hasEnvWithExpr {
		var err error
		rForEnv, err = rv.getR()
		if err != nil {
			return err
		}
	}

	var merged []string
	if len(envs) > 0 {
		merged = deduplicateEnv(envs)
	}

	rv.res.Env, err = resolveEnvValues(merged, rv.res.SensitiveEnv, rv.res.StrictEnv, rForEnv, rv.fs)
	return err
}

func (rv *resolver) resolveUlimitOptions() error {
	rawUlimits, err := pickStringConfigs(
		rv.cli.CderunUlimits, rv.cli.Ulimits, "CDERUN_ULIMIT", ",", rv.tool, rv.toolExists,
		toolUlimitsGetter,
		rv.global, globalUlimitsGetter,
		rv.fs,
	)
	if err != nil {
		return err
	}

	rForUlimits, err := rv.getResolverIfNeeded(rawUlimits)
	if err != nil {
		return err
	}

	rv.res.Ulimits, err = resolveUlimitsFromRaws(rawUlimits, rForUlimits)
	return err
}

func (rv *resolver) resolveSysctlOptions() error {
	rawSysctls, err := pickStringConfigs(
		rv.cli.CderunSysctls, rv.cli.Sysctls, "CDERUN_SYSCTL", ",", rv.tool, rv.toolExists,
		toolSysctlsGetter,
		rv.global, globalSysctlsGetter,
		rv.fs,
	)
	if err != nil {
		return err
	}

	rForSysctls, err := rv.getResolverIfNeeded(rawSysctls)
	if err != nil {
		return err
	}

	rv.res.Sysctls, err = resolveSysctlsFromRaws(rawSysctls, rForSysctls)
	return err
}

const podmanSystemSocket = "/run/podman/podman.sock"

func findPodmanSocket(fs FileSystem) string {
	if uid := fs.Getuid(); uid >= 0 {
		path := fmt.Sprintf("/run/user/%d/podman/podman.sock", uid)
		if _, err := fs.Stat(path); err == nil {
			return path
		}
	}
	if _, err := fs.Stat(podmanSystemSocket); err == nil {
		return podmanSystemSocket
	}
	return ""
}

func detectRuntimeFromFS(fs FileSystem) (string, string) {
	if _, err := fs.Stat("/var/run/docker.sock"); err == nil {
		return "docker", "/var/run/docker.sock"
	}
	if _, err := fs.Stat("/run/containerd/containerd.sock"); err == nil {
		return "containerd", "/run/containerd/containerd.sock"
	}
	if path := findPodmanSocket(fs); path != "" {
		return "podman", path
	}
	return "", ""
}

// EngineFamily represents the family classification of a container engine.
type EngineFamily string

const (
	EngineFamilyDockerCompat EngineFamily = "docker-compat-api"
	EngineFamilyContainerd   EngineFamily = "containerd-api"
	EngineFamilyNerdctl      EngineFamily = "nerdctl"
)

// EngineFamily returns the engine family for the resolved engine.
func (r *ResolvedConfig) EngineFamily() EngineFamily {
	switch strings.ToLower(r.Engine) {
	case "docker", "podman":
		return EngineFamilyDockerCompat
	case "containerd":
		return EngineFamilyContainerd
	case "nerdctl":
		return EngineFamilyNerdctl
	default:
		return EngineFamilyDockerCompat
	}
}

// IsAPIBased returns true if the engine communicates via an API protocol.
func (r *ResolvedConfig) IsAPIBased() bool {
	f := r.EngineFamily()
	return f == EngineFamilyDockerCompat || f == EngineFamilyContainerd
}

// IsCLIBased returns true if the engine communicates via a CLI wrapper.
func (r *ResolvedConfig) IsCLIBased() bool {
	return r.EngineFamily() == EngineFamilyNerdctl
}

func (rv *resolver) determineEngineFromWinner() error {
	engineVal, engineSet := rv.getEngineOptionWinner()

	if engineSet && engineVal != "" {
		if strings.Contains(engineVal, "{{") || strings.HasPrefix(engineVal, "~") {
			r, err := rv.getR()
			if err != nil {
				return err
			}
			resolved, err := r.ResolveString(engineVal)
			if err != nil {
				return err
			}
			rv.res.Engine = resolved
		} else {
			rv.res.Engine = engineVal
		}
	}
	return nil
}

func deduceEngineFromSocketPath(socketPath string) string {
	socketName := strings.TrimRight(socketPath, "/")
	if idx := strings.LastIndexByte(socketName, '/'); idx != -1 {
		socketName = socketName[idx+1:]
	}
	if strings.Contains(socketName, "podman") {
		return "podman"
	}
	if strings.Contains(socketName, "containerd") {
		return "containerd"
	}
	return "docker"
}

func (rv *resolver) autoDetectEngineAndSocket() {
	if _, isReal := rv.fs.(RealFileSystem); isReal {
		autoDetectMu.RLock()
		cachedRuntime := autoDetectedRuntime
		cachedSocketPath := autoDetectedSocketPath
		autoDetectMu.RUnlock()

		if cachedRuntime != "" {
			rv.res.Engine = cachedRuntime
			rv.res.SocketPath = cachedSocketPath
		} else {
			autoDetectMu.Lock()
			if autoDetectedRuntime != "" {
				rv.res.Engine = autoDetectedRuntime
				rv.res.SocketPath = autoDetectedSocketPath
			} else {
				detectedRuntime, detectedSocketPath := detectRuntimeFromFS(rv.fs)
				if detectedRuntime != "" {
					autoDetectedRuntime = detectedRuntime
					autoDetectedSocketPath = detectedSocketPath
					rv.res.Engine = detectedRuntime
					rv.res.SocketPath = detectedSocketPath
				}
			}
			autoDetectMu.Unlock()
		}
	} else {
		detectedRuntime, detectedSocketPath := detectRuntimeFromFS(rv.fs)
		if detectedRuntime != "" {
			rv.res.Engine = detectedRuntime
			rv.res.SocketPath = detectedSocketPath
		}
	}

	if rv.res.Engine == "" {
		rv.res.Engine = "docker"
		rv.res.SocketPath = "/var/run/docker.sock"
	}
}

func defaultSocketPathForEngine(engine string) string {
	switch engine {
	case "podman":
		return podmanSystemSocket
	case "containerd", "nerdctl":
		return "/run/containerd/containerd.sock"
	default:
		return "/var/run/docker.sock"
	}
}

func (rv *resolver) getEngineOptionWinner() (engineVal string, engineSet bool) {
	// Layer 1: CLI Flags (P1 override & P2 flag)
	if set, val := getPtrVal(rv.cli.CderunEngine); set {
		return val, true
	}
	if set, val := getPtrVal(rv.cli.Engine); set {
		return val, true
	}

	// Layer 2: Environment Variables (P3)
	if env := rv.fs.Getenv("CDERUN_ENGINE"); env != "" {
		return env, true
	}

	// Layer 3: Global Configuration (P5)
	if rv.global != nil && rv.global.Engine != "" {
		return rv.global.Engine, true
	}

	return "", false
}

func isEngineName(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "docker", "podman", "containerd", "nerdctl":
		return true
	default:
		return false
	}
}

func (rv *resolver) resolveOciRuntime() error {
	var winner string
	var found bool

	// Layer 1: P1 Overrides (--cderun-oci-runtime > --cderun-runtime)
	if set, val := getPtrVal(rv.cli.CderunOciRuntime); set && val != "" {
		winner, found = val, true
	} else if set, val := getPtrVal(rv.cli.CderunRuntime); set && val != "" {
		winner, found = val, true
	}

	// Layer 1: P2 Flags (--oci-runtime > --runtime)
	if !found {
		if set, val := getPtrVal(rv.cli.OciRuntime); set && val != "" {
			winner, found = val, true
		} else if set, val := getPtrVal(rv.cli.Runtime); set && val != "" {
			winner, found = val, true
		}
	}

	// Layer 2: P3 Env Vars (CDERUN_OCI_RUNTIME > CDERUN_RUNTIME)
	if !found {
		if env := rv.fs.Getenv("CDERUN_OCI_RUNTIME"); env != "" {
			winner, found = env, true
		} else if env := rv.fs.Getenv("CDERUN_RUNTIME"); env != "" {
			winner, found = env, true
		}
	}

	// Layer 3: P4 Tool Config
	if !found && rv.toolExists {
		if rv.tool.OciRuntime != "" {
			winner, found = rv.tool.OciRuntime, true
		} else if rv.tool.Runtime != "" {
			winner, found = rv.tool.Runtime, true
		}
	}

	// Layer 4: P5 Global Config
	if !found && rv.global != nil {
		if rv.global.Defaults.OciRuntime != "" {
			winner, found = rv.global.Defaults.OciRuntime, true
		} else if rv.global.Defaults.Runtime != "" {
			winner, found = rv.global.Defaults.Runtime, true
		} else if rv.global.Runtime != "" {
			winner, found = rv.global.Runtime, true
		}
	}

	if !found || winner == "" {
		return nil
	}

	if isEngineName(winner) {
		return &InvalidConfigError{
			Field: "runtime",
			Value: winner,
			Err:   fmt.Errorf("container engine specification has moved to '--engine'; use '--engine %s' instead", winner),
		}
	}

	if strings.Contains(winner, "{{") || strings.HasPrefix(winner, "~") {
		r, err := rv.getR()
		if err != nil {
			return err
		}
		resolved, err := r.ResolveString(winner)
		if err != nil {
			return err
		}
		if isEngineName(resolved) {
			return &InvalidConfigError{
				Field: "runtime",
				Value: resolved,
				Err:   fmt.Errorf("container engine specification has moved to '--engine'; use '--engine %s' instead", resolved),
			}
		}
		rv.res.OciRuntime = resolved
	} else {
		rv.res.OciRuntime = winner
	}

	return nil
}

func (rv *resolver) resolveRuntimeAndSocket() error {
	// Path resolution & Auto-detection (Socket)
	{
		var errPath error
		rv.res.SocketPath, errPath = rv.resolvePathValue(
			"socket-path",
			"CDERUN_SOCKET_PATH",
			nil,
			globalSocketPathGetter,
			"",
		)
		if errPath != nil {
			return errPath
		}
	}

	if err := rv.determineEngineFromWinner(); err != nil {
		return err
	}

	if rv.res.Engine == "" {
		if rv.res.SocketPath != "" {
			rv.res.Engine = deduceEngineFromSocketPath(rv.res.SocketPath)
		} else {
			rv.autoDetectEngineAndSocket()
		}
	}

	rv.res.Runtime = rv.res.Engine

	if rv.res.SocketPath == "" && rv.res.Engine == "podman" {
		rv.res.SocketPath = findPodmanSocket(rv.fs)
	}
	if rv.res.SocketPath == "" {
		rv.res.SocketPath = defaultSocketPathForEngine(rv.res.Engine)
	}
	rv.res.SocketPath = strings.TrimPrefix(rv.res.SocketPath, "unix://")
	return nil
}

func (rv *resolver) resolveTransitiveOptions() error {
	// Transitive options (MountTools -> MountCderun -> MountSocket)
	p2SetTools, p2ValTools := getPtrVal(rv.cli.MountTools)
	p1SetTools, p1ValTools := getPtrVal(rv.cli.CderunMountTools)

	var rawTools []string
	if p1SetTools {
		rawTools = strings.Split(p1ValTools, ",")
	} else if p2SetTools {
		rawTools = strings.Split(p2ValTools, ",")
	} else if env, ok := rv.fs.LookupEnv("CDERUN_MOUNT_TOOLS"); ok {
		rawTools = strings.Split(env, ",")
	} else if tool, ok := rv.tools[rv.subcommand]; ok && tool.MountTools != nil {
		rawTools = tool.MountTools
	} else if rv.global != nil && rv.global.Defaults.MountTools != nil {
		rawTools = rv.global.Defaults.MountTools
	}

	r, err := rv.getResolverIfNeeded(rawTools)
	if err != nil {
		return err
	}
	if r == nil && rv.r != nil {
		r = rv.r
	}

	rv.res.MountTools = resolveStringSliceCommaOpt(
		OptionDef[[]string]{EnvKey: "CDERUN_MOUNT_TOOLS",
			ToolGetter:   toolMountToolsGetter,
			GlobalGetter: globalMountToolsGetter},
		p1SetTools, p1ValTools,
		p2SetTools, p2ValTools,
		rv.tool, rv.toolExists, rv.global, r, rv.fs,
	)
	for _, tool := range rv.res.MountTools {
		if err := ValidateToolName(tool); err != nil {
			return fmt.Errorf("invalid tool name in mount-tools: %w", err)
		}
	}

	// Resolve mount-all-tools (transitive trigger)
	rv.res.MountAllTools, err = rv.resolveBoolOption("mount-all-tools", rv.cli.CderunMountAllTools, rv.cli.MountAllTools)
	if err != nil {
		return err
	}

	var mountCderunSpecified bool
	rv.res.MountCderun, mountCderunSpecified, err = rv.resolveBoolOptionInfo("mount-cderun", rv.cli.CderunMountCderun, rv.cli.MountCderun)
	if err != nil {
		return err
	}
	if !mountCderunSpecified {
		rv.res.MountCderun = len(rv.res.MountTools) > 0 || rv.res.MountAllTools
	}

	{
		var errPath error
		rv.res.MountCderunPath, errPath = rv.resolvePathValue(
			"mount-cderun-path",
			"CDERUN_MOUNT_CDERUN_PATH",
			toolMountCderunPathGetter,
			globalMountCderunPathGetter,
			"",
		)
		if errPath != nil {
			return errPath
		}
	}

	var mountCderunSocketSpecified bool
	rv.res.MountCderunSocket, mountCderunSocketSpecified, err = rv.resolveBoolOptionInfo("mount-cderun-socket", rv.cli.CderunMountCderunSocket, rv.cli.MountCderunSocket)
	if err != nil {
		return err
	}
	_ = mountCderunSocketSpecified

	var mountSocketSpecified bool
	rv.res.MountSocket, mountSocketSpecified, err = rv.resolveBoolOptionInfo("mount-socket", rv.cli.CderunMountSocket, rv.cli.MountSocket)
	if err != nil {
		return err
	}
	if !mountSocketSpecified {
		rv.res.MountSocket = rv.res.MountCderun
	}

	{
		var errPath error
		rv.res.MountSocketPath, errPath = rv.resolvePathValue(
			"mount-socket-path",
			"CDERUN_MOUNT_SOCKET_PATH",
			toolMountSocketPathGetter,
			globalMountSocketPathGetter,
			rv.res.SocketPath,
		)
		if errPath != nil {
			return errPath
		}
	}
	return nil
}

func (rv *resolver) resolveCustomParsing() error {
	// Duration and Slice options
	// Resolve hang-timeout via registry entry (skipped in resolveStandardOptions)
	if opt, ok := GetStringOption("hang-timeout"); ok {
		if err := rv.applyDurationOption(opt, &rv.res.HangTimeout, false); err != nil {
			return err
		}
	}

	for _, opt := range StringSliceOptions {
		if opt.SkipResolution {
			continue
		}

		if err := rv.applyStringSliceOption(opt); err != nil {
			return err
		}
	}

	// Integer & Float options
	for _, opt := range IntOptions {
		if err := rv.applyIntOption(opt); err != nil {
			return err
		}
	}

	if rv.res.PullMaxRetries <= 0 {
		return &InvalidConfigError{Field: "pull-max-retries", Value: fmt.Sprintf("%d", rv.res.PullMaxRetries), Err: errors.New("must be greater than 0")}
	}

	// Resolve pull-backoff-base via registry
	if opt, ok := GetStringOption("pull-backoff-base"); ok {
		if err := rv.applyDurationOption(opt, &rv.res.PullBackoffBase, true); err != nil {
			return err
		}
	}

	if err := rv.resolveDeviceOptions(); err != nil {
		return err
	}

	// Resolve memory via registry
	if opt, ok := GetStringOption("memory"); ok {
		if err := rv.applyMemoryOption(opt, &rv.res.Memory); err != nil {
			return err
		}
	}

	for _, opt := range Float64Options {
		if err := rv.applyFloat64Option(opt); err != nil {
			return err
		}
	}

	var hostCtx *HostContext
	if rv.global != nil {
		hostCtx = rv.global.HostContext
	}
	rv.res.HostContext = hostCtx

	if rv.r != nil {
		if err := rv.r.Error(); err != nil {
			return err
		}
	}
	return nil
}





















func resolveConfigPath(p1Set bool, p1Val string, cliSet bool, cliVal string, envKey string, subcommand string, tools ToolsConfig, toolGetter func(ToolConfig) ConfigPath, global *CDERunConfig, globalGetter func(*CDERunConfig) ConfigPath, fallback string, r *ExpressionResolver, pathType string, fs FileSystem) (string, error) {
	var cp ConfigPath
	var baseDir string
	if r != nil {
		baseDir = r.Pwd
	} else {
		wd, err := fs.Getwd()
		if err != nil {
			return "", err
		}
		baseDir = wd
	}

	if p1Set {
		cp = ConfigPath{Raw: p1Val, BaseDir: baseDir}
	} else if cliSet {
		cp = ConfigPath{Raw: cliVal, BaseDir: baseDir}
	} else if envKey == "CDERUN_MOUNT_SOCKET_PATH" && fs.Getenv("CDERUN_MOUNT_CDERUN_SOCKET_PATH") != "" {
		cp = ConfigPath{Raw: fs.Getenv("CDERUN_MOUNT_CDERUN_SOCKET_PATH"), BaseDir: baseDir}
	} else if env := fs.Getenv(envKey); env != "" {
		cp = ConfigPath{Raw: env, BaseDir: baseDir}
	} else {
		found := false
		if tools != nil && toolGetter != nil {
			if tool, ok := tools[subcommand]; ok {
				if t := toolGetter(tool); !t.IsEmpty() {
					cp = t
					found = true
				}
			}
		}
		if !found && global != nil && globalGetter != nil {
			if g := globalGetter(global); !g.IsEmpty() {
				cp = g
				found = true
			}
		}
		if !found {
			cp = ConfigPath{Raw: fallback, BaseDir: baseDir}
		}
	}

	switch pathType {
	case "volume":
		return cp.ResolveVolume(r)
	case "device":
		return cp.ResolveDevice(r)
	default:
		return cp.Resolve(r)
	}
}

func (rv *resolver) resolveDeviceOptions() error {
	wd, err := rv.getWd()
	if err != nil {
		return err
	}
	dcs, err := pickConfigs(
		rv.cli.CderunDevices, rv.cli.Devices, "CDERUN_DEVICE", ",", rv.tool, rv.toolExists,
		toolDevicesGetter,
		rv.global, globalDevicesGetter,
		func(s, src string) (DeviceConfig, error) {
			parsed, ok := ParseDeviceConfig(s)
			if !ok {
				switch src {
				case "override":
					return DeviceConfig{}, fmt.Errorf("invalid device config (override): %q", s)
				case "env":
					return DeviceConfig{}, fmt.Errorf("invalid device config in CDERUN_DEVICE: %q", s)
				default:
					return DeviceConfig{}, fmt.Errorf("invalid device config: %q", s)
				}
			}
			parsed.SetBaseDir(wd)
			return parsed, nil
		},
		rv.fs,
	)
	if err != nil {
		return err
	}

	var rForDevices *ExpressionResolver
	if needsResolverForDevices(dcs, rv.global) {
		rForDevices, err = rv.getR()
		if err != nil {
			return err
		}
	}

	var errDevices error
	rv.res.Devices, errDevices = resolveDevicesFromConfigs(dcs, rForDevices)
	return errDevices
}
