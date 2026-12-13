package blueprint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrUnsupportedOS is returned when a blueprint does not support the host OS.
var ErrUnsupportedOS = errors.New("this game server is not available for this operating system")

// InputError lists every invalid field: variables by key, agreements as "agreement:<id>",
// keys as "key:<id>".
type InputError struct {
	Fields map[string]string
}

func (e *InputError) Error() string {
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + e.Fields[k]
	}
	return "invalid input: " + strings.Join(parts, "; ")
}

// SupportsOS reports whether the blueprint runs on goos ("linux", "windows").
func (b *Blueprint) SupportsOS(goos string) bool { return contains(b.OS, goos) }

// ApplyDefaults returns vars with every missing or empty variable set to its default.
func (b *Blueprint) ApplyDefaults(vars map[string]string) map[string]string {
	out := make(map[string]string, len(b.Variables))
	for k, v := range vars {
		out[k] = v
	}
	for _, v := range b.Variables {
		if strings.TrimSpace(out[v.Key]) == "" {
			out[v.Key] = v.Default
		}
	}
	return out
}

var safeOptionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// ValidateInput checks required variables, agreements and key patterns before creating a server.
// vars may omit variables that have defaults. The error is an *InputError.
func (b *Blueprint) ValidateInput(vars map[string]string, agreements map[string]bool, keys map[string]string) error {
	bad := map[string]string{}
	vals := b.ApplyDefaults(vars)
	for _, v := range b.Variables {
		val := vals[v.Key]
		if strings.ContainsAny(val, "\r\n\x00") {
			bad[v.Key] = "must be a single line"
			continue
		}
		if strings.TrimSpace(val) == "" {
			if v.Required {
				bad[v.Key] = "is required"
			}
			continue
		}
		switch v.Type {
		case "number":
			if _, err := strconv.Atoi(strings.TrimSpace(val)); err != nil {
				bad[v.Key] = "must be a whole number"
			}
		case "boolean":
			if val != "true" && val != "false" {
				bad[v.Key] = "must be true or false"
			}
		case "select":
			if v.OptionsFrom != "" {
				if !safeOptionRe.MatchString(val) {
					bad[v.Key] = "is not a valid version"
				}
			} else if !contains(v.Options, val) {
				bad[v.Key] = "must be one of " + strings.Join(v.Options, ", ")
			}
		}
	}
	for _, a := range b.Agreements {
		if a.Required && !agreements[a.ID] {
			bad["agreement:"+a.ID] = "must be accepted"
		}
	}
	for _, k := range b.Keys {
		val := strings.TrimSpace(keys[k.ID])
		if val == "" {
			if k.Required {
				bad["key:"+k.ID] = k.Label + " is required"
			}
			continue
		}
		if strings.ContainsAny(val, "\r\n\x00\"") {
			bad["key:"+k.ID] = "contains invalid characters"
			continue
		}
		if k.Pattern != "" && !regexp.MustCompile(k.Pattern).MatchString(val) {
			bad["key:"+k.ID] = "does not look like a valid " + k.Label
		}
	}
	if len(bad) > 0 {
		return &InputError{Fields: bad}
	}
	return nil
}

// ---------- persisted install state ----------

const stateDir = ".hostdeck"
const stateFile = "blueprint.json"

type installState struct {
	Blueprint     string            `json:"blueprint"`
	JavaVersion   string            `json:"javaVersion,omitempty"`
	DotnetVersion string            `json:"dotnetVersion,omitempty"`
	Resolved      map[string]string `json:"resolved,omitempty"`
	InstalledAt   time.Time         `json:"installedAt"`
	UpdatedAt     time.Time         `json:"updatedAt,omitempty"`
}

func loadState(root string) *installState {
	data, err := os.ReadFile(filepath.Join(root, stateDir, stateFile))
	if err != nil {
		return nil
	}
	var s installState
	if json.Unmarshal(data, &s) != nil {
		return nil
	}
	return &s
}

func saveState(root string, s *installState) error {
	dir := filepath.Join(root, stateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	tmp := filepath.Join(dir, stateFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, stateFile))
}

// ---------- template data ----------

func (b *Blueprint) baseData(c Context, root string, vars, resolved map[string]string) map[string]any {
	d := map[string]any{}
	for _, h := range helperNames {
		d[h] = ""
	}
	for k, v := range resolved {
		d[k] = v
	}
	for _, v := range b.Variables {
		d[v.Key] = vars[v.Key]
	}
	for _, k := range b.Keys {
		d["key_"+k.ID] = strings.TrimSpace(c.Keys[k.ID])
	}
	for _, p := range b.Ports {
		port := p.Default
		if c.Ports != nil && c.Ports[p.Name] > 0 {
			port = c.Ports[p.Name]
		}
		d["port_"+p.Name] = port
	}
	mem := c.MemoryMB
	if mem <= 0 {
		mem = b.Requirements.RecommendedMemoryMB
	}
	if mem <= 0 {
		mem = 1024
	}
	half := mem / 2
	if half < 256 {
		half = mem
	}
	d["mem"], d["mem_half"] = mem, half
	d["server_dir"] = root
	cache, _ := filepath.Abs(c.CacheDir)
	d["cache_dir"] = cache
	d["steamcmd_dir"] = steamcmdDir(cache)
	d["os"], d["arch"] = runtime.GOOS, runtime.GOARCH
	d["exe_suffix"] = exeSuffix()
	d["path_list_sep"] = string(os.PathListSeparator)
	for _, n := range []string{"java", "java_home", "java_bin", "java_version", "dotnet", "dotnet_root"} {
		d[n] = ""
	}
	return d
}

func setJavaData(d map[string]any, javaExe, version string) {
	bin := filepath.Dir(javaExe)
	d["java"], d["java_bin"], d["java_home"], d["java_version"] = javaExe, bin, filepath.Dir(bin), version
}

func setDotnetData(d map[string]any, dotnetExe string) {
	d["dotnet"], d["dotnet_root"] = dotnetExe, filepath.Dir(dotnetExe)
}

// ---------- install / update ----------

type runEnv struct {
	b     *Blueprint
	c     Context
	root  string
	data  map[string]any
	hints map[string]string
	logf  func(string)
	prog  func(float64)
	state *installState
}

func (b *Blueprint) prepare(ctx context.Context, c Context, update bool) (*runEnv, error) {
	logf := c.Log
	if logf == nil {
		logf = func(string) {}
	}
	if !b.SupportsOS(runtime.GOOS) {
		return nil, fmt.Errorf("%s: %w", b.Name, ErrUnsupportedOS)
	}
	if c.ServerDir == "" || c.CacheDir == "" {
		return nil, errors.New("ServerDir and CacheDir are required")
	}
	root, err := filepath.Abs(c.ServerDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.CacheDir, 0o755); err != nil {
		return nil, err
	}
	vars := b.ApplyDefaults(c.Vars)
	if err := b.ValidateInput(vars, c.Agreements, c.Keys); err != nil {
		return nil, err
	}
	prev := loadState(root)
	pinned := ""
	if update && prev != nil && prev.Blueprint == b.ID {
		pinned = prev.Resolved["mc_version"]
	}
	resolved, hints, err := b.resolveHelpers(ctx, vars, pinned, logf)
	if err != nil {
		return nil, err
	}
	e := &runEnv{b: b, c: c, root: root, hints: hints, logf: logf, prog: c.Progress}
	e.data = b.baseData(c, root, vars, resolved)
	e.state = &installState{Blueprint: b.ID, Resolved: resolved, InstalledAt: time.Now().UTC()}
	if prev != nil && !prev.InstalledAt.IsZero() && update {
		e.state.InstalledAt = prev.InstalledAt
		e.state.UpdatedAt = time.Now().UTC()
	}
	if err := e.provisionRuntimes(ctx); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *runEnv) progress(f float64) {
	if e.prog != nil {
		e.prog(f)
	}
}

func (e *runEnv) provisionRuntimes(ctx context.Context) error {
	r := e.b.Requirements
	cache, _ := filepath.Abs(e.c.CacheDir)
	switch r.Runtime {
	case "java":
		v, err := render(r.JavaVersion, e.data, e.hints)
		if err != nil {
			return fmt.Errorf("javaVersion: %w", err)
		}
		v = strings.TrimSpace(v)
		e.logf("Preparing Java " + v + "...")
		exe, err := ensureJava(ctx, cache, v, e.logf, scale(e.prog, 0, 0.08))
		if err != nil {
			return err
		}
		setJavaData(e.data, exe, v)
		e.state.JavaVersion = v
	case "dotnet":
		v, err := render(r.DotnetVersion, e.data, e.hints)
		if err != nil {
			return fmt.Errorf("dotnetVersion: %w", err)
		}
		v = strings.TrimSpace(v)
		exe, err := ensureDotnet(ctx, cache, v, e.logf, scale(e.prog, 0, 0.08))
		if err != nil {
			return err
		}
		setDotnetData(e.data, exe)
		e.state.DotnetVersion = v
	}
	if r.SteamCMD {
		steamMu.Lock()
		_, err := ensureSteamCMD(ctx, cache, e.logf)
		steamMu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (e *runEnv) writeAgreements() error {
	for _, a := range e.b.Agreements {
		if a.Write == nil || !e.c.Agreements[a.ID] {
			continue
		}
		file, err := render(a.Write.File, e.data, e.hints)
		if err != nil {
			return err
		}
		content, err := render(a.Write.Content, e.data, e.hints)
		if err != nil {
			return err
		}
		p, err := JailPath(e.root, file)
		if err != nil {
			return err
		}
		if err := writeFile(p, strings.NewReader(content), 0o644); err != nil {
			return err
		}
		e.logf(fmt.Sprintf("Accepted %q → wrote %s", a.Label, file))
	}
	return nil
}

func (e *runEnv) runSteps(ctx context.Context, steps []Step) error {
	n := len(steps)
	for i, s := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		from := 0.1 + 0.88*float64(i)/float64(n)
		to := 0.1 + 0.88*float64(i+1)/float64(n)
		e.progress(from)
		if err := e.runStep(ctx, s, scale(e.prog, from, to)); err != nil {
			return fmt.Errorf("step %d (%s): %w", i+1, s.kind(), err)
		}
	}
	return nil
}

// RunInstall writes accepted agreements and runs the install steps into c.ServerDir,
// provisioning Java/.NET/SteamCMD into c.CacheDir as needed.
func (b *Blueprint) RunInstall(ctx context.Context, c Context) error {
	e, err := b.prepare(ctx, c, false)
	if err != nil {
		return err
	}
	e.logf(fmt.Sprintf("Installing %s into %s", b.Name, e.root))
	if err := e.writeAgreements(); err != nil {
		return err
	}
	if err := e.runSteps(ctx, b.Install); err != nil {
		return err
	}
	if err := saveState(e.root, e.state); err != nil {
		return err
	}
	e.progress(1)
	e.logf("Install complete")
	return nil
}

// RunUpdate runs the update steps (or the install steps if none), keeping Update.Preserve.
// With version "latest", Minecraft-style blueprints stay on the installed game version and only
// take newer builds; pick an explicit version to move to a newer game version.
func (b *Blueprint) RunUpdate(ctx context.Context, c Context) (err error) {
	e, err := b.prepare(ctx, c, true)
	if err != nil {
		return err
	}
	steps := b.Update.Steps
	if len(steps) == 0 {
		steps = b.Install
	}
	e.logf(fmt.Sprintf("Updating %s in %s", b.Name, e.root))
	restore, err := preserveOut(e.root, b.Update.Preserve, e.logf)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := restore(); rerr != nil {
			e.logf("Restoring preserved files failed: " + rerr.Error())
			if err == nil {
				err = rerr
			}
		}
	}()
	if err := e.writeAgreements(); err != nil {
		return err
	}
	if err := e.runSteps(ctx, steps); err != nil {
		return err
	}
	if err := saveState(e.root, e.state); err != nil {
		return err
	}
	e.progress(1)
	e.logf("Update complete")
	return nil
}

// EnsureRuntimes provisions the Java/.NET/SteamCMD the installed server needs (e.g. after the
// cache was cleared) without touching server files.
func (b *Blueprint) EnsureRuntimes(ctx context.Context, c Context) error {
	logf := c.Log
	if logf == nil {
		logf = func(string) {}
	}
	root, err := filepath.Abs(c.ServerDir)
	if err != nil {
		return err
	}
	st := loadState(root)
	vars := b.ApplyDefaults(c.Vars)
	var resolved map[string]string
	if st != nil {
		resolved = st.Resolved
	}
	e := &runEnv{b: b, c: c, root: root, logf: logf, prog: c.Progress, hints: map[string]string{}}
	e.data = b.baseData(c, root, vars, resolved)
	e.state = &installState{}
	if st != nil && st.JavaVersion != "" && b.Requirements.Runtime == "java" {
		cache, _ := filepath.Abs(c.CacheDir)
		_, err := ensureJava(ctx, cache, st.JavaVersion, logf, c.Progress)
		return err
	}
	return e.provisionRuntimes(ctx)
}

// preserveOut moves the paths matching patterns to a sibling folder and returns a function that
// moves them back (replacing anything the update created there). A leftover sibling folder from
// an interrupted update is restored first, so user data is never lost.
func preserveOut(root string, patterns []string, logf func(string)) (func() error, error) {
	side := root + ".hd-preserve"
	if _, err := os.Stat(side); err == nil {
		logf("Restoring files kept by an interrupted update...")
		if err := moveBack(side, root); err != nil {
			return nil, err
		}
	}
	noop := func() error { return nil }
	if len(patterns) == 0 {
		return noop, nil
	}
	var moved []string
	for _, pat := range patterns {
		if err := checkRelGlob(pat); err != nil {
			return nil, err
		}
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pat)))
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			rel, err := filepath.Rel(root, m)
			if err != nil || !within(root, m) || rel == "." {
				continue
			}
			if contains(moved, rel) {
				continue
			}
			dst := filepath.Join(side, rel)
			if rel == preserveManifest {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return nil, err
			}
			// Record before moving, so an interruption can always be recovered.
			manifest, _ := json.Marshal(append(moved, rel))
			if err := os.WriteFile(filepath.Join(side, preserveManifest), manifest, 0o644); err != nil {
				return nil, err
			}
			if err := os.Rename(m, dst); err != nil {
				moveBack(side, root)
				return nil, fmt.Errorf("preserve %s: %w (is the server stopped?)", rel, err)
			}
			moved = append(moved, rel)
		}
	}
	if len(moved) > 0 {
		logf(fmt.Sprintf("Keeping %d preserved paths: %s", len(moved), strings.Join(moved, ", ")))
	}
	return func() error {
		if len(moved) == 0 {
			os.RemoveAll(side)
			return nil
		}
		return moveBack(side, root)
	}, nil
}

const preserveManifest = ".hd-preserve.json"

// moveBack moves every path listed in side's manifest back into root, replacing what the
// update put there, then removes side.
func moveBack(side, root string) error {
	data, err := os.ReadFile(filepath.Join(side, preserveManifest))
	if err != nil {
		return fmt.Errorf("preserved files are in %s (manifest unreadable: %v); move them back by hand", side, err)
	}
	var rels []string
	if err := json.Unmarshal(data, &rels); err != nil {
		return fmt.Errorf("preserved files are in %s (bad manifest); move them back by hand", side)
	}
	var firstErr error
	for _, rel := range rels {
		src := filepath.Join(side, rel)
		dst := filepath.Join(root, rel)
		if !within(side, src) || !within(root, dst) {
			continue
		}
		if _, err := os.Lstat(src); err != nil {
			continue // already moved back
		}
		if err := os.RemoveAll(dst); err != nil && firstErr == nil {
			firstErr = err
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil && firstErr == nil {
			firstErr = err
			continue
		}
		if err := os.Rename(src, dst); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return fmt.Errorf("restore preserved files from %s: %w", side, firstErr)
	}
	return os.RemoveAll(side)
}

// ---------- start ----------

// ResolveStart renders the start command for the current OS. It needs a completed install
// (runtimes are looked up in the cache, never downloaded here: see EnsureRuntimes).
func (b *Blueprint) ResolveStart(c Context) (Launch, error) {
	if !b.SupportsOS(runtime.GOOS) {
		return Launch{}, fmt.Errorf("%s: %w", b.Name, ErrUnsupportedOS)
	}
	root, err := filepath.Abs(c.ServerDir)
	if err != nil {
		return Launch{}, err
	}
	cache, _ := filepath.Abs(c.CacheDir)
	vars := b.ApplyDefaults(c.Vars)
	st := loadState(root)
	var resolved map[string]string
	if st != nil {
		resolved = st.Resolved
	}
	data := b.baseData(c, root, vars, resolved)
	hints := map[string]string{}
	switch b.Requirements.Runtime {
	case "java":
		v := ""
		if st != nil {
			v = st.JavaVersion
		}
		if v == "" {
			if v, err = render(b.Requirements.JavaVersion, data, hints); err != nil {
				return Launch{}, err
			}
		}
		exe, err := javaPath(cache, strings.TrimSpace(v))
		if err != nil {
			return Launch{}, err
		}
		setJavaData(data, exe, v)
	case "dotnet":
		v := ""
		if st != nil {
			v = st.DotnetVersion
		}
		if v == "" {
			if v, err = render(b.Requirements.DotnetVersion, data, hints); err != nil {
				return Launch{}, err
			}
		}
		exe, err := dotnetPath(cache, strings.TrimSpace(v))
		if err != nil {
			return Launch{}, err
		}
		setDotnetData(data, exe)
	}

	cmd := b.Start.command(runtime.GOOS)
	exe, err := render(cmd.Exe, data, hints)
	if err != nil {
		return Launch{}, fmt.Errorf("start exe: %w", err)
	}
	exe = strings.TrimSpace(exe)
	var args []string
	for i, a := range cmd.Args {
		expand := strings.HasPrefix(a, "...")
		r, err := render(strings.TrimPrefix(a, "..."), data, hints)
		if err != nil {
			return Launch{}, fmt.Errorf("start arg %d: %w", i, err)
		}
		if expand {
			args = append(args, splitArgs(r)...)
			continue
		}
		if r == "" {
			continue // conditional args render to nothing
		}
		args = append(args, r)
	}
	dir := root
	if b.Start.Dir != "" {
		d, err := render(b.Start.Dir, data, hints)
		if err != nil {
			return Launch{}, err
		}
		if dir, err = JailPath(root, d); err != nil {
			return Launch{}, err
		}
	}
	exe, err = resolveExe(root, dir, exe)
	if err != nil {
		return Launch{}, err
	}
	var env []string
	keys := make([]string, 0, len(b.Start.Env))
	for k := range b.Start.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, err := render(b.Start.Env[k], data, hints)
		if err != nil {
			return Launch{}, fmt.Errorf("start env %s: %w", k, err)
		}
		env = append(env, k+"="+v)
	}
	return Launch{Exe: exe, Args: args, Env: env, Dir: dir}, nil
}

// resolveExe turns a relative exe into an absolute path inside the server (start dir first,
// then server root). Bare names that are not server files (bash, cmd) are left for PATH lookup.
func resolveExe(root, dir, exe string) (string, error) {
	if exe == "" {
		return "", errors.New("start command is empty")
	}
	if filepath.IsAbs(exe) {
		return exe, nil
	}
	for _, base := range []string{dir, root} {
		rel, err := filepath.Rel(root, filepath.Join(base, filepath.FromSlash(exe)))
		if err != nil {
			continue
		}
		p, err := JailPath(root, filepath.ToSlash(rel))
		if err != nil {
			return "", err
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if runtime.GOOS != "windows" && st.Mode()&0o111 == 0 {
				os.Chmod(p, st.Mode()|0o755)
			}
			return p, nil
		}
	}
	if strings.ContainsAny(exe, `/\`) {
		return "", fmt.Errorf("%s not found in the server folder (is the server installed?)", exe)
	}
	return exe, nil
}
