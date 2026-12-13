// Package blueprint parses game templates and runs their install/update steps.
//
// This file is the contract used by the rest of the backend. The engine
// (engine.go, steps.go, runtimes.go, ...) implements the functions declared at
// the bottom. See docs/BLUEPRINTS.md.
package blueprint

import (
	"context"
	"io/fs"
)

type Blueprint struct {
	ID          string `yaml:"id" json:"id"`
	Name        string `yaml:"name" json:"name"`
	Category    string `yaml:"category" json:"category"`
	Description string `yaml:"description" json:"description"`
	Icon        string `yaml:"icon" json:"icon"`
	// Image is the official artwork URL (Steam store header or project logo). It is never
	// bundled: the panel fetches it from the source once and caches it locally.
	Image        string       `yaml:"image" json:"-"`
	ImageFit     string       `yaml:"imageFit" json:"-"` // cover (wide art, default) | contain (logo)
	OS           []string     `yaml:"os" json:"os"`
	Requirements Requirements `yaml:"requirements" json:"requirements"`
	Variables    []Variable   `yaml:"variables" json:"variables"`
	Agreements   []Agreement  `yaml:"agreements" json:"agreements"`
	Keys         []Key        `yaml:"keys" json:"keys"`
	Ports        []PortSpec   `yaml:"ports" json:"ports"`
	Install      []Step       `yaml:"install" json:"-"`
	Start        StartSpec    `yaml:"start" json:"-"`
	Stop         StopSpec     `yaml:"stop" json:"-"`
	Update       UpdateSpec   `yaml:"update" json:"-"`
	Backup       BackupSpec   `yaml:"backup" json:"-"`

	raw string // source YAML, used to find which dynamic helpers a blueprint needs
}

type Requirements struct {
	Runtime             string `yaml:"runtime" json:"runtime"` // java | dotnet | none
	JavaVersion         string `yaml:"javaVersion" json:"-"`
	DotnetVersion       string `yaml:"dotnetVersion" json:"-"` // e.g. "8.0" (channel), when runtime is dotnet
	SteamCMD            bool   `yaml:"steamcmd" json:"-"`
	MinMemoryMB         int    `yaml:"minMemoryMB" json:"minMemoryMB"`
	RecommendedMemoryMB int    `yaml:"recommendedMemoryMB" json:"recommendedMemoryMB"`
}

type Variable struct {
	Key         string   `yaml:"key" json:"key"`
	Label       string   `yaml:"label" json:"label"`
	Type        string   `yaml:"type" json:"type"` // text | number | select | boolean
	Default     string   `yaml:"default" json:"default"`
	Options     []string `yaml:"options" json:"options,omitempty"`
	OptionsFrom string   `yaml:"optionsFrom" json:"-"`
	Required    bool     `yaml:"required" json:"required,omitempty"`
	Description string   `yaml:"description" json:"description,omitempty"`
}

type Agreement struct {
	ID       string     `yaml:"id" json:"id"`
	Label    string     `yaml:"label" json:"label"`
	URL      string     `yaml:"url" json:"url"`
	Required bool       `yaml:"required" json:"required"`
	Write    *FileWrite `yaml:"write" json:"-"`
}

type FileWrite struct {
	File    string `yaml:"file"`
	Content string `yaml:"content"`
}

type Key struct {
	ID          string `yaml:"id" json:"id"`
	Label       string `yaml:"label" json:"label"`
	URL         string `yaml:"url" json:"url"`
	Required    bool   `yaml:"required" json:"required"`
	Pattern     string `yaml:"pattern" json:"pattern,omitempty"`
	Placeholder string `yaml:"placeholder" json:"placeholder,omitempty"`
	Description string `yaml:"description" json:"description,omitempty"`
}

type PortSpec struct {
	Name     string `yaml:"name" json:"name"`
	Default  int    `yaml:"default" json:"default"`
	Protocol string `yaml:"protocol" json:"protocol"` // tcp | udp | both
}

// Step is one install/update action. Exactly one field is set.
type Step struct {
	Download *DownloadStep `yaml:"download,omitempty"`
	SteamCMD *SteamCMDStep `yaml:"steamcmd,omitempty"`
	Extract  *ExtractStep  `yaml:"extract,omitempty"`
	File     *FileStep     `yaml:"file,omitempty"`
	Set      *SetStep      `yaml:"set,omitempty"`
	Run      *RunStep      `yaml:"run,omitempty"`
}

type DownloadStep struct {
	URL    string `yaml:"url"`
	To     string `yaml:"to"`
	SHA256 string `yaml:"sha256"`
	SHA1   string `yaml:"sha1"` // some sources (Mojang) only publish SHA-1
}
type SteamCMDStep struct {
	App      string `yaml:"app"`
	Validate bool   `yaml:"validate"`
	Beta     string `yaml:"beta"`
}
type ExtractStep struct {
	File   string `yaml:"file"`
	To     string `yaml:"to"`
	Strip  int    `yaml:"strip"`
	Delete bool   `yaml:"delete"` // remove the archive after extracting
}
type FileStep struct {
	Path      string `yaml:"path"`
	Content   string `yaml:"content"`
	Overwrite bool   `yaml:"overwrite"`
}
type SetStep struct {
	Path   string            `yaml:"path"`
	Format string            `yaml:"format"` // properties | cfg | ini | json | toml | xml-property
	Values map[string]string `yaml:"values"`
}
type RunStep struct {
	Linux   string `yaml:"linux"`
	Windows string `yaml:"windows"`
}

type Command struct {
	Exe  string   `yaml:"exe"`
	Args []string `yaml:"args"`
}

type StartSpec struct {
	Linux          Command           `yaml:"linux"`
	Windows        Command           `yaml:"windows"`
	Env            map[string]string `yaml:"env"`
	ReadyPattern   string            `yaml:"readyPattern"`
	PlayersPattern string            `yaml:"playersPattern"`
	ListCommand    string            `yaml:"listCommand"`
	Dir            string            `yaml:"dir"` // working dir relative to the server dir (default ".")
}

type StopSpec struct {
	Command    string `yaml:"command"`
	TimeoutSec int    `yaml:"timeoutSec"`
}

type UpdateSpec struct {
	Steps    []Step   `yaml:"steps"`
	Preserve []string `yaml:"preserve"`
}

type BackupSpec struct {
	Include []string `yaml:"include"`
	Exclude []string `yaml:"exclude"`
}

// Context is everything the engine needs to install or start one server.
type Context struct {
	ServerDir  string            // absolute path of the server's root folder
	CacheDir   string            // shared cache: runtimes (java), steamcmd, downloads
	Vars       map[string]string // user variables (already defaulted)
	Ports      map[string]int    // port name -> assigned port
	Keys       map[string]string // key id -> value
	Agreements map[string]bool   // agreement id -> accepted
	MemoryMB   int
	Log        func(line string)      // install output, streamed to the UI
	Progress   func(fraction float64) // 0..1, optional
}

// Launch is a resolved start command.
type Launch struct {
	Exe  string
	Args []string
	Env  []string // KEY=VALUE, appended to the process environment
	Dir  string
}

// ---- Engine API (implemented in this package) ----

// Load parses and validates every *.yaml in fsys.
// func Load(fsys fs.FS) ([]*Blueprint, error)

// Install runs agreements writes + install steps into ctx.ServerDir, provisioning runtimes/steamcmd as needed.
// func (b *Blueprint) RunInstall(ctx context.Context, c Context) error

// RunUpdate runs update steps (or install steps if none), keeping Update.Preserve.
// func (b *Blueprint) RunUpdate(ctx context.Context, c Context) error

// ResolveStart renders the start command for the current OS.
// func (b *Blueprint) ResolveStart(c Context) (Launch, error)

// ValidateInput checks required variables, agreements and key patterns before creating a server.
// func (b *Blueprint) ValidateInput(vars map[string]string, agreements map[string]bool, keys map[string]string) error

var _ = fs.FS(nil)
var _ context.Context
