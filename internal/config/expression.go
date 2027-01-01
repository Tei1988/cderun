package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const MaxDirectiveFileSize = 1024 * 1024 // 1MB

type fileCacheEntry struct {
	content     string
	err         error
	isSizeLimit bool
}

type statCacheEntry struct {
	info os.FileInfo
	err  error
}

type anchorRange struct {
	start int // inclusive index of the first '{'
	end   int // exclusive index after the last '}'
}

// scanAnchors finds all top-level matched {{...}} expression ranges in a string.
// It handles nested braces and treats unmatched openers as literal text.
// It performs a single-pass scan to ensure O(n) complexity.
func scanAnchors(s string, buf []anchorRange) []anchorRange {
	firstBrace := strings.Index(s, "{{")
	if firstBrace == -1 {
		return nil
	}

	res := buf[:0]
	hasNesting := false
	depth := 0
	start := 0

	for i := firstBrace; i < len(s)-1; {
		idx := strings.IndexAny(s[i:], "{}")
		if idx == -1 {
			break
		}
		i += idx
		if i >= len(s)-1 {
			break
		}

		if s[i] == '{' && s[i+1] == '{' {
			if depth == 0 {
				start = i
			}
			depth++
			if depth > 1 || (i+2 < len(s) && s[i+2] == '{') {
				hasNesting = true
			}
			i += 2
		} else if s[i] == '}' && s[i+1] == '}' {
			if i+2 < len(s) && s[i+2] == '}' {
				hasNesting = true
			}
			if depth > 0 {
				depth--
				if depth == 0 && !hasNesting {
					res = append(res, anchorRange{start: start, end: i + 2})
				}
			}
			i += 2
		} else {
			i++
		}
	}

	if !hasNesting && depth == 0 {
		if len(res) == 0 {
			return nil
		}
		return res
	}

	var stackBuf [32]int
	var allPairsBuf [32]anchorRange
	stack := stackBuf[:0]
	allPairs := allPairsBuf[:0]

	for i := firstBrace; i < len(s)-1; {
		idx := strings.IndexAny(s[i:], "{}")
		if idx == -1 {
			break
		}
		i += idx
		if i >= len(s)-1 {
			break
		}

		if s[i] == '{' && s[i+1] == '{' {
			stack = append(stack, i)
			i += 2
		} else if s[i] == '}' && s[i+1] == '}' {
			if len(stack) > 0 {
				start := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				allPairs = append(allPairs, anchorRange{start: start, end: i + 2})
			}
			i += 2
		} else {
			i++
		}
	}

	if len(allPairs) == 0 {
		return nil
	}

	res = buf[:0]
	lastStart := len(s) + 1
	for i := len(allPairs) - 1; i >= 0; i-- {
		p := allPairs[i]
		if p.end <= lastStart {
			res = append(res, p)
			lastStart = p.start
		}
	}

	slices.Reverse(res)

	return res
}

// ExpressionResolver handles resolution of {{...}} expressions and tilde expansion in config values.
type ExpressionResolver struct {
	skipReverseResolution bool
	fs                    FileSystem
	Home                  string
	Pwd                   string
	HostContext           *HostContext
	shared                atomic.Pointer[resolverSharedState]
	err                   error
}

type resolverSharedState struct {
	mu         sync.RWMutex
	fileCache  map[string]fileCacheEntry
	statCache  map[string]statCacheEntry
	loader     *ConfigLoader
	cacheOnce  sync.Once
	loaderOnce sync.Once
}

func NewExpressionResolver(hostCtx *HostContext) (*ExpressionResolver, error) {
	return NewExpressionResolverWithFS(hostCtx, RealFileSystem{})
}

func NewExpressionResolverWithFS(hostCtx *HostContext, fs FileSystem) (*ExpressionResolver, error) {
	home, err := fs.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}
	pwd, err := fs.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get current working directory: %w", err)
	}
	return &ExpressionResolver{
		fs:          fs,
		Home:        home,
		Pwd:         pwd,
		HostContext: hostCtx,
	}, nil
}

// Error returns the first error encountered during expression resolution.
func (r *ExpressionResolver) Error() error {
	return r.err
}

// WithoutReverseResolution preserves base variables while resolving container destinations.
func (r *ExpressionResolver) WithoutReverseResolution() *ExpressionResolver {
	if r == nil {
		return nil
	}
	r.ensureShared()
	res := &ExpressionResolver{
		fs:                    r.fs,
		Home:                  r.Home,
		Pwd:                   r.Pwd,
		HostContext:           r.HostContext,
		skipReverseResolution: true,
		err:                   r.err,
	}
	res.shared.Store(r.shared.Load())
	return res
}

func (r *ExpressionResolver) ensureShared() {
	if r.shared.Load() == nil {
		ns := &resolverSharedState{}
		r.shared.CompareAndSwap(nil, ns)
	}
}

func (r *ExpressionResolver) getShared() *resolverSharedState {
	if r == nil {
		return nil
	}
	r.ensureShared()
	return r.shared.Load()
}

func (r *ExpressionResolver) ensureFileCache() {
	shared := r.getShared()
	shared.cacheOnce.Do(func() {
		shared.fileCache = make(map[string]fileCacheEntry)
		shared.statCache = make(map[string]statCacheEntry)
	})
}

func (r *ExpressionResolver) ensureLoader() {
	shared := r.getShared()
	shared.loaderOnce.Do(func() {
		if shared.loader == nil {
			shared.loader = NewConfigLoaderWithFS(r.fs)
		}
	})
}

func (r *ExpressionResolver) setError(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *ExpressionResolver) Stat(name string) (os.FileInfo, error) {
	r.ensureFileCache()
	shared := r.getShared()

	shared.mu.RLock()
	cached, ok := shared.statCache[name]
	shared.mu.RUnlock()
	if ok {
		return cached.info, cached.err
	}

	info, err := r.fs.Stat(name)

	shared.mu.Lock()
	shared.statCache[name] = statCacheEntry{info: info, err: err}
	shared.mu.Unlock()

	return info, err
}

// Resolve processes a value (string, slice, or map) and resolves any expressions or tilde expansion found.
func (r *ExpressionResolver) Resolve(v any) any {
	if r.err != nil {
		return v
	}
	switch val := v.(type) {
	case string:
		return r.resolveString(val)
	case []any:
		for i, item := range val {
			val[i] = r.Resolve(item)
		}
		return val
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			val[k] = r.Resolve(val[k])
		}
		return val
	default:
		return v
	}
}

// ResolveString resolves expressions and tilde expansion in a string.
func (r *ExpressionResolver) ResolveString(s string) (string, error) {
	res := r.resolveString(s)
	return res, r.err
}

func (r *ExpressionResolver) resolveString(s string) string {
	return r.expandString(s, true)
}

func (r *ExpressionResolver) expandString(s string, expandTilde bool) string {
	if r.err != nil || s == "" {
		return s
	}

	hasBrace := strings.IndexByte(s, '{') != -1
	hasTilde := expandTilde && strings.HasPrefix(s, "~")

	// Fast-path: no brace character and no tilde expansion
	if !hasBrace && !hasTilde {
		return s
	}

	hasExpr := hasBrace && strings.Contains(s, "{{")

	// Fast-path: no expressions and no tilde expansion
	if !hasExpr && !hasTilde {
		return s
	}

	// 1. Resolve {{...}} expressions
	resolved := s
	if hasExpr {
		// Optimization: handle exact matches of magic words or simple directives (e.g. "{{HOME}}", "{{env:KEY}}")
		if len(s) >= 4 && s[0] == '{' && s[1] == '{' && s[len(s)-2] == '}' && s[len(s)-1] == '}' {
			content := strings.TrimSpace(s[2 : len(s)-2])
			if !strings.Contains(content, "{{") && !strings.Contains(content, "}}") { // No nested expressions
				res, err := r.resolveDirective(content)
				if err == nil && (len(res) < 2 || res[0] != '{' || res[1] != '{') {
					resolved = res
					hasExpr = false // Resolved
				}
			}
		}

		if hasExpr {
			var anchorBuf [32]anchorRange
			ranges := scanAnchors(s, anchorBuf[:0])
			if len(ranges) > 0 {
				var arr [2048]byte
				buf := arr[:0]
				last := 0
				sbInitialized := false
				for _, rng := range ranges {
					if r.err != nil {
						if sbInitialized {
							buf = append(buf, s[last:rng.start]...)
							buf = append(buf, s[rng.start:rng.end]...)
						}
					} else {
						content := strings.TrimSpace(s[rng.start+2 : rng.end-2])

						var res string
						var err error

						// Escape mechanism: {{{{...}}}} -> {{...}}
						if len(content) >= 4 && content[0] == '{' && content[1] == '{' && content[len(content)-2] == '}' && content[len(content)-1] == '}' {
							res = content
						} else {
							res, err = r.resolveExpression(content)
						}

						if err != nil {
							r.setError(err)
							if sbInitialized {
								buf = append(buf, s[last:rng.start]...)
								buf = append(buf, s[rng.start:rng.end]...)
							}
						} else {
							if !sbInitialized {
								// Bounded allowance (16 bytes per range or expansion delta) so short ranges fit within 512B stack buffer
								expansion := len(res) - (rng.end - rng.start)
								if expansion < 16 {
									expansion = 16
								}
								needed := len(s) + len(ranges)*expansion
								if needed > len(arr) {
									buf = make([]byte, 0, needed)
								}
								buf = append(buf, s[:rng.start]...)
								sbInitialized = true
							} else {
								buf = append(buf, s[last:rng.start]...)
							}
							buf = append(buf, res...)
						}
					}
					last = rng.end
				}
				if sbInitialized {
					buf = append(buf, s[last:]...)
					resolved = string(buf)
				}
			}
		}
	}

	if r.err != nil {
		return resolved
	}

	// 2. Expand ~ if it's at the beginning
	if expandTilde && strings.HasPrefix(resolved, "~") {
		if resolved == "~" {
			return r.Home
		}
		if strings.HasPrefix(resolved, "~/") {
			return filepath.Join(r.Home, resolved[2:])
		}
		// Fallback for cases like ~user (though not explicitly supported as primary feature)
		return expandHome(resolved, r.Home)
	}

	return resolved
}

func (r *ExpressionResolver) resolveExpression(content string) (string, error) {
	prefix, _, _ := strings.Cut(content, ":")
	switch prefix {
	case "env", "file", "find_dir":
		// These directives expand their primary and fallback independently.
	default:
		if strings.Contains(content, "{{") {
			content = r.resolveString(content)
			if r.err != nil {
				return "", r.err
			}
		}
	}
	return r.resolveDirective(content)
}

// splitDirectiveInput finds a fallback separator outside nested expressions.
func splitDirectiveInput(input string) (string, string, bool) {
	separator := strings.Index(input, ":-")
	if separator < 0 {
		return input, "", false
	}
	if opener := strings.Index(input, "{{"); opener >= 0 && opener < separator {
		var buf [8]anchorRange
		start := 0
		for _, anchor := range scanAnchors(input, buf[:0]) {
			if i := strings.Index(input[start:anchor.start], ":-"); i >= 0 {
				separator = start + i
				return input[:separator], input[separator+2:], true
			}
			start = anchor.end
		}
		separator = strings.Index(input[start:], ":-")
		if separator < 0 {
			return input, "", false
		}
		separator += start
	}
	return input[:separator], input[separator+2:], true
}

func (r *ExpressionResolver) resolveFallback(directive, value string) (string, error) {
	value = r.expandString(value, false)
	if r.err != nil {
		return "", r.err
	}
	if err := validatePathChars(value); err != nil {
		return "", fmt.Errorf("security validation failed for %s directive default value: %w", directive, err)
	}
	return value, nil
}

func (r *ExpressionResolver) resolveDirective(content string) (string, error) {
	// 1. Magic Words
	switch content {
	case "HOME":
		return r.Home, nil
	case "PWD":
		return r.Pwd, nil
	case "BASE_HOME":
		if r.HostContext != nil && r.HostContext.HomeDir != "" {
			return r.HostContext.HomeDir, nil
		}
		return r.Home, nil
	case "BASE_PWD":
		if r.HostContext != nil && r.HostContext.WorkingDir != "" {
			return r.HostContext.WorkingDir, nil
		}
		return r.Pwd, nil
	case "UID":
		return r.getUID(), nil
	case "GID":
		return r.getGID(), nil
	case "BASE_UID":
		if r.HostContext != nil && r.HostContext.UID != "" {
			return r.HostContext.UID, nil
		}
		return r.getUID(), nil
	case "BASE_GID":
		if r.HostContext != nil && r.HostContext.GID != "" {
			return r.HostContext.GID, nil
		}
		return r.getGID(), nil
	}

	// 2. Directives
	if after, ok := strings.CutPrefix(content, "file:"); ok {
		return r.resolveFile(after)
	}

	if after, ok := strings.CutPrefix(content, "find_dir:"); ok {
		return r.resolveFindDir(after)
	}

	if after, ok := strings.CutPrefix(content, "env:"); ok {
		return r.resolveEnv(after)
	}

	// Strict resolution (T11): error on unknown directives or magic words.
	// Heuristic: ALL_UPPER (magic word style) or contains ":" (directive style).
	isMagicWordCandidate := len(content) > 0
	for i := 0; i < len(content); i++ {
		c := content[i]
		if (c < 'A' || c > 'Z') && c != '_' && (c < '0' || c > '9') {
			isMagicWordCandidate = false
			break
		}
	}
	if isMagicWordCandidate || strings.IndexByte(content, ':') >= 0 {
		return "", fmt.Errorf("unknown directive or magic word: %q", content)
	}

	return "{{" + content + "}}", nil // Keep as is if it doesn't look like a directive
}

func (r *ExpressionResolver) resolveFile(input string) (string, error) {
	filename, defaultValue, hasDefault := splitDirectiveInput(input)
	filename = r.expandString(filename, false)
	if r.err != nil {
		return "", r.err
	}

	if err := validatePathChars(filename); err != nil {
		return "", fmt.Errorf("invalid character in file directive parameter: %w", err)
	}
	if filename == "." || filename == ".." || HasParentTraversal(filename) || filepath.IsAbs(filename) || !filepath.IsLocal(filename) || strings.ContainsAny(filename, "/\\") {
		return "", fmt.Errorf("only a single file name is allowed in file directive: %q", filename)
	}

	r.ensureFileCache()
	shared := r.getShared()
	shared.mu.RLock()
	cached, ok := shared.fileCache[filename]
	shared.mu.RUnlock()

	if ok {
		if cached.err != nil {
			if cached.isSizeLimit || !hasDefault {
				return "", cached.err
			}
			return r.resolveFallback("file", defaultValue)
		}
		if cached.content == "" && hasDefault {
			return r.resolveFallback("file", defaultValue)
		}
		return cached.content, nil
	}

	r.ensureLoader()
	shared = r.getShared()
	paths := shared.loader.FindConfigs(filename)
	if len(paths) == 0 {
		err := fmt.Errorf("file not found: %q", filename)
		shared.mu.Lock()
		shared.fileCache[filename] = fileCacheEntry{err: err}
		shared.mu.Unlock()
		if hasDefault {
			return r.resolveFallback("file", defaultValue)
		}
		return "", err
	}

	info, err := r.Stat(paths[0])
	if err != nil {
		wrappedErr := fmt.Errorf("failed to stat file %q: %w", paths[0], err)
		shared.mu.Lock()
		shared.fileCache[filename] = fileCacheEntry{err: wrappedErr}
		shared.mu.Unlock()
		if hasDefault {
			return r.resolveFallback("file", defaultValue)
		}
		return "", wrappedErr
	}

	if info.Size() > MaxDirectiveFileSize {
		err := fmt.Errorf("file %q is too large (%d bytes, max %d)", paths[0], info.Size(), MaxDirectiveFileSize)
		shared.mu.Lock()
		shared.fileCache[filename] = fileCacheEntry{err: err, isSizeLimit: true}
		shared.mu.Unlock()
		return "", err
	}

	data, err := r.fs.ReadFile(paths[0])
	if err != nil {
		wrappedErr := fmt.Errorf("failed to read file %q: %w", paths[0], err)
		shared.mu.Lock()
		shared.fileCache[filename] = fileCacheEntry{err: wrappedErr}
		shared.mu.Unlock()
		if hasDefault {
			return r.resolveFallback("file", defaultValue)
		}
		return "", wrappedErr
	}

	if int64(len(data)) > MaxDirectiveFileSize {
		err := fmt.Errorf("file %q is too large (%d bytes, max %d)", paths[0], len(data), MaxDirectiveFileSize)
		shared.mu.Lock()
		shared.fileCache[filename] = fileCacheEntry{err: err, isSizeLimit: true}
		shared.mu.Unlock()
		return "", err
	}

	result := strings.TrimSpace(string(data))
	shared.mu.Lock()
	shared.fileCache[filename] = fileCacheEntry{content: result}
	shared.mu.Unlock()

	if result == "" && hasDefault {
		return r.resolveFallback("file", defaultValue)
	}

	return result, nil
}

func (r *ExpressionResolver) resolveFindDir(input string) (string, error) {
	name, defaultValue, hasDefault := splitDirectiveInput(input)
	name = r.expandString(name, false)
	if r.err != nil {
		return "", r.err
	}
	if err := validatePathChars(name); err != nil {
		return "", fmt.Errorf("invalid character in find_dir directive parameter: %w", err)
	}
	if name == "." || name == ".." || HasParentTraversal(name) || filepath.IsAbs(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("only a single file or directory name is allowed in find_dir directive: %q", name)
	}

	r.ensureLoader()
	shared := r.getShared()
	paths := shared.loader.FindConfigs(name)
	if len(paths) == 0 {
		if hasDefault {
			return r.resolveFallback("find_dir", defaultValue)
		}
		return "", fmt.Errorf("item not found for find_dir: %q", name)
	}

	dir := filepath.Dir(paths[0])
	absDir, err := r.fs.Abs(dir)
	if err != nil {
		if hasDefault {
			return r.resolveFallback("find_dir", defaultValue)
		}
		return "", fmt.Errorf("failed to get absolute path for %q: %w", dir, err)
	}

	return r.applyReverseResolution(absDir)
}

// resolveEnv returns the value of an environment variable.
// It mirrors os.Getenv behavior and returns an empty string if the key is missing.
// It supports default value syntax: {{env:KEY:-default}}.
func (r *ExpressionResolver) getUID() string {
	if r.fs != nil {
		uid := r.fs.Getuid()
		if uid >= 0 {
			return fmt.Sprintf("%d", uid)
		}
		if envUID := r.fs.Getenv("UID"); envUID != "" {
			return envUID
		}
	}
	return "0"
}

func (r *ExpressionResolver) getGID() string {
	if r.fs != nil {
		gid := r.fs.Getgid()
		if gid >= 0 {
			return fmt.Sprintf("%d", gid)
		}
		if envGID := r.fs.Getenv("GID"); envGID != "" {
			return envGID
		}
	}
	return "0"
}

func (r *ExpressionResolver) resolveEnv(input string) (string, error) {
	key, defaultValue, hasDefault := splitDirectiveInput(input)
	key = r.expandString(key, false)
	if r.err != nil {
		return "", r.err
	}
	if err := ValidateEnvKey(key); err != nil {
		return "", fmt.Errorf("security validation failed for env directive key: %w", err)
	}
	val := r.fs.Getenv(key)
	if hasDefault && val == "" {
		return r.resolveFallback("env", defaultValue)
	}
	if err := validatePathChars(val); err != nil {
		return "", fmt.Errorf("security validation failed for env directive value: %w", err)
	}
	return val, nil
}

func (r *ExpressionResolver) applyReverseResolution(absPath string) (string, error) {
	if r.skipReverseResolution || r.HostContext == nil || r.HostContext.Level == 0 {
		return absPath, nil
	}

	abs := absPath
	if !filepath.IsAbs(abs) {
		a, err := r.fs.Abs(abs)
		if err != nil {
			return "", fmt.Errorf("failed to get absolute path for %q: %w", abs, err)
		}
		abs = a
	}

	found := false
	bestRel := ""
	bestSource := ""
	bestTarget := ""
	maxLevel := -1

	for _, m := range r.HostContext.Mounts {
		rel, err := filepath.Rel(m.Target, abs)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if len(m.Target) > len(bestTarget) || (len(m.Target) == len(bestTarget) && m.Level > maxLevel) {
				maxLevel = m.Level
				bestTarget = m.Target
				bestSource = m.Source
				bestRel = rel
				found = true
			}
		}
	}

	if found {
		// The OverlayFS fallback mapping (target "/") is a last resort that redirects
		// container scratch-space paths onto the container rootfs as seen from the Base
		// Host. A path that already belongs to the Base Host namespace (typically produced
		// by {{BASE_HOME}} or {{BASE_PWD}}) must never be rewritten through it: the result
		// would be a rootfs-prefixed path that does not exist, making the nested bind mount
		// fail with "bind source path does not exist".
		//
		// Containment in a Base Host root does not by itself prove that the path originated
		// from a Base Host expression, because a Base Host root can overlap a directory that
		// also exists inside the container. The fallback is therefore preserved whenever the
		// path is actually present on the Execution Host: only paths that cannot be container
		// scratch space bypass it.
		if isRootMountTarget(bestTarget) && r.isBaseHostPath(abs) && !r.existsOnExecutionHost(abs) {
			return abs, nil
		}
		return filepath.Join(bestSource, bestRel), nil
	}
	return abs, nil
}

// isRootMountTarget reports whether the mount target refers to the filesystem root.
// Only the automatically discovered OverlayFS fallback mapping uses such a target.
func isRootMountTarget(target string) bool {
	return target == "/" || target == string(filepath.Separator)
}

// isBaseHostPath reports whether absPath is located under a Base Host (Level 0) root.
// Only roots that differ from their execution host counterpart are considered: when both
// sides share the same path the mapping direction is ambiguous, so the regular mount table
// lookup stays in charge. Containment is a necessary but not sufficient signal that the
// path came from a Base Host expression, so callers must combine it with
// existsOnExecutionHost before bypassing the OverlayFS fallback.
func (r *ExpressionResolver) isBaseHostPath(absPath string) bool {
	if r.HostContext == nil {
		return false
	}
	for _, pair := range [...]struct{ baseHost, executionHost string }{
		{r.HostContext.HomeDir, r.Home},
		{r.HostContext.WorkingDir, r.Pwd},
	} {
		root := pair.baseHost
		if root == "" || root == pair.executionHost || !filepath.IsAbs(root) || filepath.Dir(root) == root {
			continue
		}
		rel, err := filepath.Rel(root, absPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return true
	}
	return false
}

// existsOnExecutionHost reports whether absPath is present in the current Execution Host
// filesystem. The OverlayFS fallback mapping exists to reach files that physically live in
// the container, so a path that is absent there cannot be container scratch space.
func (r *ExpressionResolver) existsOnExecutionHost(absPath string) bool {
	if r.fs == nil {
		return false
	}
	_, err := r.Stat(absPath)
	return err == nil
}
