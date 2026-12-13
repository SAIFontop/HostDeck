package blueprint

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrNotImplemented is kept for callers written against the early stub.
var ErrNotImplemented = errors.New("blueprint engine: not implemented")

var (
	idRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

var (
	validCategories = map[string]bool{"minecraft": true, "cfx": true, "steam": true, "other": true}
	validOS         = map[string]bool{"linux": true, "windows": true}
	validRuntimes   = map[string]bool{"": true, "none": true, "java": true, "dotnet": true}
	validVarTypes   = map[string]bool{"text": true, "number": true, "select": true, "boolean": true, "password": true}
	validProtocols  = map[string]bool{"tcp": true, "udp": true, "both": true}
	validFormats    = map[string]bool{"properties": true, "cfg": true, "ini": true, "json": true, "toml": true, "xml-property": true}
)

// Load parses and validates every *.yaml / *.yml in the root of fsys.
// Valid blueprints are always returned; if any file fails, the error joins every failure
// (so a caller may log it and keep going with the valid ones).
func Load(fsys fs.FS) ([]*Blueprint, error) {
	var names []string
	for _, pat := range []string{"*.yaml", "*.yml"} {
		m, err := fs.Glob(fsys, pat)
		if err != nil {
			return nil, err
		}
		names = append(names, m...)
	}
	sort.Strings(names)
	var out []*Blueprint
	var errs []error
	seen := map[string]string{}
	for _, n := range names {
		data, err := fs.ReadFile(fsys, n)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", n, err))
			continue
		}
		b, err := Parse(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path.Base(n), err))
			continue
		}
		if prev, dup := seen[b.ID]; dup {
			errs = append(errs, fmt.Errorf("%s: duplicate blueprint id %q (also in %s)", path.Base(n), b.ID, prev))
			continue
		}
		seen[b.ID] = path.Base(n)
		out = append(out, b)
	}
	return out, errors.Join(errs...)
}

// Merge returns base plus extra; an extra blueprint replaces a base one with the same id.
// Order: base order (with replacements in place), then new extra ids in their own order.
func Merge(base, extra []*Blueprint) []*Blueprint {
	byID := make(map[string]*Blueprint, len(extra))
	for _, b := range extra {
		byID[b.ID] = b
	}
	out := make([]*Blueprint, 0, len(base)+len(extra))
	used := map[string]bool{}
	for _, b := range base {
		if o, ok := byID[b.ID]; ok {
			out = append(out, o)
			used[b.ID] = true
			continue
		}
		out = append(out, b)
	}
	for _, b := range extra {
		if !used[b.ID] {
			out = append(out, b)
		}
	}
	return out
}

// Parse decodes one blueprint strictly (unknown fields are errors) and validates it.
func Parse(data []byte) (*Blueprint, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var b Blueprint
	if err := dec.Decode(&b); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("only one YAML document per file is allowed")
	}
	b.raw = string(data)
	if b.Stop.TimeoutSec == 0 {
		b.Stop.TimeoutSec = 30
	}
	if b.Requirements.Runtime == "" {
		b.Requirements.Runtime = "none"
	}
	for i := range b.Ports {
		if b.Ports[i].Protocol == "" {
			b.Ports[i].Protocol = "tcp"
		}
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return &b, nil
}

// Validate checks the blueprint's structure, ids, patterns, steps and templates.
func (b *Blueprint) Validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if !idRe.MatchString(b.ID) {
		bad("id %q must match [a-z0-9-]", b.ID)
	}
	if strings.TrimSpace(b.Name) == "" {
		bad("name is required")
	}
	if !validCategories[b.Category] {
		bad("category %q must be minecraft, cfx, steam or other", b.Category)
	}
	if len(b.OS) == 0 {
		bad("os must list at least one of linux, windows")
	}
	seenOS := map[string]bool{}
	for _, o := range b.OS {
		if !validOS[o] {
			bad("os %q must be linux or windows", o)
		}
		if seenOS[o] {
			bad("os %q listed twice", o)
		}
		seenOS[o] = true
	}
	r := b.Requirements
	if !validRuntimes[r.Runtime] {
		bad("requirements.runtime %q must be java, dotnet or none", r.Runtime)
	}
	if r.Runtime == "java" && r.JavaVersion == "" {
		bad("requirements.javaVersion is required when runtime is java")
	}
	if r.Runtime == "dotnet" && r.DotnetVersion == "" {
		bad("requirements.dotnetVersion is required when runtime is dotnet")
	}
	if r.MinMemoryMB < 0 || r.RecommendedMemoryMB < 0 {
		bad("requirements memory must not be negative")
	}

	names := map[string]string{} // template name -> what defines it
	claim := func(name, what string) {
		if prev, ok := names[name]; ok {
			bad("%s %q collides with %s", what, name, prev)
			return
		}
		names[name] = what
	}

	for i, v := range b.Variables {
		where := fmt.Sprintf("variables[%d]", i)
		if !nameRe.MatchString(v.Key) {
			bad("%s: key %q must match [a-z][a-z0-9_]*", where, v.Key)
		}
		if isBuiltinName(v.Key) {
			bad("%s: key %q is a reserved built-in name", where, v.Key)
		}
		claim(v.Key, "variable")
		if v.Label == "" {
			bad("%s: label is required", where)
		}
		if !validVarTypes[v.Type] {
			bad("%s: type %q must be text, number, select, boolean or password", where, v.Type)
		}
		if v.Type == "select" && len(v.Options) == 0 && v.OptionsFrom == "" {
			bad("%s: select needs options or optionsFrom", where)
		}
		if v.OptionsFrom != "" && !isOptionSource(v.OptionsFrom) {
			bad("%s: optionsFrom %q is unknown (have %s)", where, v.OptionsFrom, strings.Join(OptionSources, ", "))
		}
		if v.Type == "select" && len(v.Options) > 0 && v.OptionsFrom == "" && v.Default != "" && !contains(v.Options, v.Default) {
			bad("%s: default %q is not one of the options", where, v.Default)
		}
		if v.Type == "number" && v.Default != "" {
			if _, err := toInt(v.Default); err != nil {
				bad("%s: default %q is not a number", where, v.Default)
			}
		}
		if v.Type == "boolean" && v.Default != "" && v.Default != "true" && v.Default != "false" {
			bad("%s: boolean default must be true or false", where)
		}
	}

	agSeen := map[string]bool{}
	for i, a := range b.Agreements {
		where := fmt.Sprintf("agreements[%d]", i)
		if !nameRe.MatchString(a.ID) {
			bad("%s: id %q must match [a-z][a-z0-9_]*", where, a.ID)
		}
		if agSeen[a.ID] {
			bad("%s: duplicate id %q", where, a.ID)
		}
		agSeen[a.ID] = true
		if a.Label == "" {
			bad("%s: label is required", where)
		}
		if !isHTTPURL(a.URL) {
			bad("%s: url %q must be http(s)", where, a.URL)
		}
		if a.Write != nil {
			if err := checkRelPath(a.Write.File); err != nil {
				bad("%s: write.file: %v", where, err)
			}
		}
	}

	for i, k := range b.Keys {
		where := fmt.Sprintf("keys[%d]", i)
		if !nameRe.MatchString(k.ID) {
			bad("%s: id %q must match [a-z][a-z0-9_]*", where, k.ID)
		}
		claim("key_"+k.ID, "key")
		if k.Label == "" {
			bad("%s: label is required", where)
		}
		if !isHTTPURL(k.URL) {
			bad("%s: url %q must be http(s)", where, k.URL)
		}
		if k.Pattern != "" {
			if _, err := regexp.Compile(k.Pattern); err != nil {
				bad("%s: pattern: %v", where, err)
			}
		}
	}

	for i, p := range b.Ports {
		where := fmt.Sprintf("ports[%d]", i)
		if !nameRe.MatchString(p.Name) {
			bad("%s: name %q must match [a-z][a-z0-9_]*", where, p.Name)
		}
		claim("port_"+p.Name, "port")
		if p.Default < 1 || p.Default > 65535 {
			bad("%s: default %d out of range", where, p.Default)
		}
		if !validProtocols[p.Protocol] {
			bad("%s: protocol %q must be tcp, udp or both", where, p.Protocol)
		}
	}

	usesSteam := false
	checkSteps := func(prefix string, steps []Step) {
		for i, s := range steps {
			where := fmt.Sprintf("%s[%d]", prefix, i)
			if err := s.validate(); err != nil {
				bad("%s: %v", where, err)
			}
			if s.SteamCMD != nil {
				usesSteam = true
			}
		}
	}
	if len(b.Install) == 0 {
		bad("install needs at least one step")
	}
	checkSteps("install", b.Install)
	checkSteps("update.steps", b.Update.Steps)
	if usesSteam && !r.SteamCMD {
		bad("steamcmd steps need requirements.steamcmd: true")
	}
	for _, p := range b.Update.Preserve {
		if err := checkRelGlob(p); err != nil {
			bad("update.preserve %q: %v", p, err)
		}
	}

	for _, o := range b.OS {
		c := b.Start.command(o)
		if strings.TrimSpace(c.Exe) == "" {
			bad("start.%s.exe is required (os lists %s)", o, o)
		}
	}
	for _, pat := range []struct{ name, re string }{
		{"readyPattern", b.Start.ReadyPattern}, {"playersPattern", b.Start.PlayersPattern},
	} {
		if pat.re != "" {
			if _, err := regexp.Compile(pat.re); err != nil {
				bad("start.%s: %v", pat.name, err)
			}
		}
	}
	if b.Start.PlayersPattern != "" && b.Start.ListCommand == "" {
		bad("start.playersPattern needs start.listCommand")
	}
	if b.Start.Dir != "" {
		if err := checkRelPath(b.Start.Dir); err != nil && !strings.Contains(b.Start.Dir, "{{") {
			bad("start.dir: %v", err)
		}
	}
	if b.Stop.TimeoutSec < 0 {
		bad("stop.timeoutSec must not be negative")
	}

	// Templates: parse and dry-render against every known name, so typos fail at load time.
	data := b.dryData()
	for _, t := range b.templates() {
		if _, err := render(t.src, data, nil); err != nil {
			bad("%s: template: %v", t.where, err)
		}
	}
	return errors.Join(errs...)
}

func (s Step) validate() error {
	n := 0
	for _, set := range []bool{s.Download != nil, s.SteamCMD != nil, s.Extract != nil, s.File != nil, s.Set != nil, s.Run != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("a step needs exactly one of download, steamcmd, extract, file, set, run (has %d)", n)
	}
	switch {
	case s.Download != nil:
		if s.Download.URL == "" || s.Download.To == "" {
			return errors.New("download needs url and to")
		}
		return checkRelPathT(s.Download.To)
	case s.SteamCMD != nil:
		if s.SteamCMD.App == "" {
			return errors.New("steamcmd needs app")
		}
	case s.Extract != nil:
		if s.Extract.File == "" {
			return errors.New("extract needs file")
		}
		if s.Extract.Strip < 0 {
			return errors.New("extract.strip must not be negative")
		}
		if err := checkRelPathT(s.Extract.File); err != nil {
			return err
		}
		if s.Extract.To != "" {
			return checkRelPathT(s.Extract.To)
		}
	case s.File != nil:
		if s.File.Path == "" {
			return errors.New("file needs path")
		}
		return checkRelPathT(s.File.Path)
	case s.Set != nil:
		if s.Set.Path == "" || len(s.Set.Values) == 0 {
			return errors.New("set needs path and values")
		}
		if !validFormats[s.Set.Format] {
			return fmt.Errorf("set.format %q must be properties, cfg, ini, json, toml or xml-property", s.Set.Format)
		}
		return checkRelPathT(s.Set.Path)
	case s.Run != nil:
		if s.Run.Linux == "" && s.Run.Windows == "" {
			return errors.New("run needs linux and/or windows")
		}
	}
	return nil
}

func (s StartSpec) command(goos string) Command {
	if goos == "windows" {
		return s.Windows
	}
	return s.Linux
}

type tmplRef struct{ where, src string }

// templates lists every templated string of the blueprint with its location.
func (b *Blueprint) templates() []tmplRef {
	var out []tmplRef
	add := func(where, src string) {
		if src != "" {
			out = append(out, tmplRef{where, src})
		}
	}
	add("requirements.javaVersion", b.Requirements.JavaVersion)
	add("requirements.dotnetVersion", b.Requirements.DotnetVersion)
	for i, a := range b.Agreements {
		if a.Write != nil {
			add(fmt.Sprintf("agreements[%d].write.file", i), a.Write.File)
			add(fmt.Sprintf("agreements[%d].write.content", i), a.Write.Content)
		}
	}
	steps := func(prefix string, ss []Step) {
		for i, s := range ss {
			w := fmt.Sprintf("%s[%d]", prefix, i)
			switch {
			case s.Download != nil:
				add(w+".download.url", s.Download.URL)
				add(w+".download.to", s.Download.To)
				add(w+".download.sha256", s.Download.SHA256)
				add(w+".download.sha1", s.Download.SHA1)
			case s.SteamCMD != nil:
				add(w+".steamcmd.app", s.SteamCMD.App)
				add(w+".steamcmd.beta", s.SteamCMD.Beta)
			case s.Extract != nil:
				add(w+".extract.file", s.Extract.File)
				add(w+".extract.to", s.Extract.To)
			case s.File != nil:
				add(w+".file.path", s.File.Path)
				add(w+".file.content", s.File.Content)
			case s.Set != nil:
				add(w+".set.path", s.Set.Path)
				for k, v := range s.Set.Values {
					add(w+".set.values."+k, k)
					add(w+".set.values."+k, v)
				}
			case s.Run != nil:
				add(w+".run.linux", s.Run.Linux)
				add(w+".run.windows", s.Run.Windows)
			}
		}
	}
	steps("install", b.Install)
	steps("update.steps", b.Update.Steps)
	for _, o := range []string{"linux", "windows"} {
		c := b.Start.command(o)
		add("start."+o+".exe", c.Exe)
		for i, a := range c.Args {
			add(fmt.Sprintf("start.%s.args[%d]", o, i), a)
		}
	}
	for k, v := range b.Start.Env {
		add("start.env."+k, v)
	}
	add("start.dir", b.Start.Dir)
	return out
}

// dryData is a template data set with every name a blueprint may reference, filled with
// placeholder values. Used to validate templates without network or disk.
func (b *Blueprint) dryData() map[string]any {
	d := map[string]any{}
	for _, n := range builtinNames {
		d[n] = "x"
	}
	d["mem"], d["mem_half"] = 2048, 1024
	d["os"], d["arch"] = "linux", "amd64"
	for _, h := range helperNames {
		d[h] = "x"
	}
	for _, v := range b.Variables {
		d[v.Key] = v.Default
		if v.Type == "number" && v.Default == "" {
			d[v.Key] = "0"
		}
	}
	for _, k := range b.Keys {
		d["key_"+k.ID] = ""
	}
	for _, p := range b.Ports {
		d["port_"+p.Name] = p.Default
	}
	return d
}

var builtinNames = []string{
	"mem", "mem_half", "java", "java_home", "java_bin", "java_version", "dotnet", "dotnet_root",
	"server_dir", "cache_dir", "steamcmd_dir", "os", "arch", "exe_suffix", "path_list_sep",
}

func isBuiltinName(n string) bool {
	if contains(builtinNames, n) || contains(helperNames, n) {
		return true
	}
	return strings.HasPrefix(n, "port_") || strings.HasPrefix(n, "key_")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func checkRelPath(p string) error {
	if p == "" {
		return errors.New("empty path")
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || (len(p) > 1 && p[1] == ':') {
		return fmt.Errorf("%q must be relative to the server dir", p)
	}
	clean := path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q leaves the server dir", p)
	}
	return nil
}

// checkRelPathT checks a path that may contain templates (only the static shape is checked).
func checkRelPathT(p string) error {
	if strings.Contains(p, "{{") {
		return nil
	}
	return checkRelPath(p)
}

func checkRelGlob(p string) error {
	if err := checkRelPath(p); err != nil {
		return err
	}
	_, err := path.Match(p, "x")
	return err
}
