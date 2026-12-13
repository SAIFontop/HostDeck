package blueprint

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Endpoints are the upstream sources the engine talks to. Tests point them at httptest servers.
type Endpoints struct {
	PaperFill       string // PaperMC "fill" API (v3), serves paper + velocity
	MojangManifest  string
	FabricMeta      string
	ForgePromos     string
	ForgeMaven      string
	BedrockLinks    string
	CfxChangelog    string // + /{win32|linux}/server
	Adoptium        string
	DotnetMetadata  string // + /{channel}/releases.json
	SteamCMDWindows string
	SteamCMDLinux   string
}

// DefaultEndpoints are the real upstream URLs.
var DefaultEndpoints = Endpoints{
	PaperFill:       "https://fill.papermc.io",
	MojangManifest:  "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
	FabricMeta:      "https://meta.fabricmc.net",
	ForgePromos:     "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json",
	ForgeMaven:      "https://maven.minecraftforge.net",
	BedrockLinks:    "https://net-secondary.web.minecraft-services.net/api/v1.0/download/links",
	CfxChangelog:    "https://changelogs-live.fivem.net/api/changelog/versions",
	Adoptium:        "https://api.adoptium.net",
	DotnetMetadata:  "https://dotnetcli.blob.core.windows.net/dotnet/release-metadata",
	SteamCMDWindows: "https://steamcdn-a.akamaihd.net/client/installer/steamcmd.zip",
	SteamCMDLinux:   "https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz",
}

var (
	epMu      sync.RWMutex
	endpoints = DefaultEndpoints
)

// SetEndpoints replaces the upstream sources (e.g. for a mirror) and returns the previous ones.
func SetEndpoints(e Endpoints) Endpoints {
	epMu.Lock()
	defer epMu.Unlock()
	prev := endpoints
	endpoints = e
	return prev
}

func ep() Endpoints {
	epMu.RLock()
	defer epMu.RUnlock()
	return endpoints
}

// OptionSources are the valid values of a variable's optionsFrom.
var OptionSources = []string{"papermc", "velocity", "vanilla", "fabric", "forge", "bedrock", "cfx-artifacts"}

func isOptionSource(s string) bool { return contains(OptionSources, s) }

// ResolveOptions returns the choices for a variable's optionsFrom source, newest first.
// The first entry is always "latest" (or "recommended" for cfx-artifacts).
// Results are cached for 10 minutes.
func ResolveOptions(ctx context.Context, source string) ([]string, error) {
	optCache.mu.Lock()
	if e, ok := optCache.m[source]; ok && time.Since(e.at) < 10*time.Minute {
		optCache.mu.Unlock()
		return append([]string(nil), e.vals...), nil
	}
	optCache.mu.Unlock()

	var vals []string
	var err error
	switch source {
	case "papermc":
		vals, err = paperVersions(ctx, "paper")
	case "velocity":
		vals, err = paperVersions(ctx, "velocity")
	case "vanilla":
		var m *mojangManifest
		m, err = fetchMojangManifest(ctx)
		if err == nil {
			for _, v := range m.Versions {
				if v.Type == "release" {
					vals = append(vals, v.ID)
				}
			}
		}
	case "fabric":
		var gv []fabricVersion
		err = getJSON(ctx, ep().FabricMeta+"/v2/versions/game", &gv)
		for _, v := range gv {
			if v.Stable {
				vals = append(vals, v.Version)
			}
		}
	case "forge":
		var p *forgePromos
		p, err = fetchForgePromos(ctx)
		if err == nil {
			vals = p.mcVersions()
		}
	case "bedrock":
		vals = nil
	case "cfx-artifacts":
		return []string{"recommended", "latest", "optional", "critical"}, nil
	default:
		return nil, fmt.Errorf("unknown options source %q", source)
	}
	if err != nil {
		return nil, err
	}
	vals = append([]string{"latest"}, vals...)
	optCache.mu.Lock()
	optCache.m[source] = optEntry{vals: vals, at: time.Now()}
	optCache.mu.Unlock()
	return append([]string(nil), vals...), nil
}

type optEntry struct {
	vals []string
	at   time.Time
}

var optCache = struct {
	mu sync.Mutex
	m  map[string]optEntry
}{m: map[string]optEntry{}}

// ---------- PaperMC (fill v3): paper, velocity ----------

type paperVersionsResp struct {
	Versions []struct {
		Version struct {
			ID      string `json:"id"`
			Support struct {
				Status string `json:"status"`
			} `json:"support"`
			Java struct {
				Version struct {
					Minimum int `json:"minimum"`
				} `json:"version"`
			} `json:"java"`
		} `json:"version"`
		Builds []int `json:"builds"`
	} `json:"versions"`
}

type paperBuild struct {
	ID        int    `json:"id"`
	Channel   string `json:"channel"`
	Downloads map[string]struct {
		Name      string `json:"name"`
		Checksums struct {
			SHA256 string `json:"sha256"`
		} `json:"checksums"`
		URL string `json:"url"`
	} `json:"downloads"`
}

var stableVersionRe = regexp.MustCompile(`^\d+(\.\d+)*$`)

func fetchPaperVersions(ctx context.Context, project string) (*paperVersionsResp, error) {
	var r paperVersionsResp
	if err := getJSON(ctx, ep().PaperFill+"/v3/projects/"+url.PathEscape(project)+"/versions", &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// paperVersions lists stable versions (no rc/pre/SNAPSHOT) that have builds, newest first.
func paperVersions(ctx context.Context, project string) ([]string, error) {
	r, err := fetchPaperVersions(ctx, project)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, v := range r.Versions {
		if stableVersionRe.MatchString(v.Version.ID) && len(v.Builds) > 0 {
			out = append(out, v.Version.ID)
		}
	}
	sortVersionsDesc(out)
	return out, nil
}

type paperResult struct {
	Version, URL, SHA256, Java string
	Build                      int
}

// resolvePaper finds the newest stable build of project at version ("latest" = newest stable version).
func resolvePaper(ctx context.Context, project, version string) (*paperResult, error) {
	r, err := fetchPaperVersions(ctx, project)
	if err != nil {
		return nil, err
	}
	java := map[string]int{}
	var stable, all []string
	for _, v := range r.Versions {
		java[v.Version.ID] = v.Version.Java.Version.Minimum
		if len(v.Builds) == 0 {
			continue
		}
		all = append(all, v.Version.ID)
		if stableVersionRe.MatchString(v.Version.ID) {
			stable = append(stable, v.Version.ID)
		}
	}
	if version == "" || version == "latest" {
		sortVersionsDesc(stable)
		if len(stable) == 0 {
			return nil, fmt.Errorf("%s: no stable version found", project)
		}
		version = stable[0]
	} else if !contains(all, version) {
		return nil, fmt.Errorf("%s: version %q not found (or has no builds)", project, version)
	}
	var builds []paperBuild
	if err := getJSON(ctx, fmt.Sprintf("%s/v3/projects/%s/versions/%s/builds", ep().PaperFill, url.PathEscape(project), url.PathEscape(version)), &builds); err != nil {
		return nil, err
	}
	var best *paperBuild
	for i := range builds {
		b := &builds[i]
		if _, ok := b.Downloads["server:default"]; !ok {
			continue
		}
		better := best == nil ||
			(b.Channel == "STABLE" && best.Channel != "STABLE") ||
			((b.Channel == "STABLE") == (best.Channel == "STABLE") && b.ID > best.ID)
		if better {
			best = b
		}
	}
	if best == nil {
		return nil, fmt.Errorf("%s %s: no downloadable build", project, version)
	}
	d := best.Downloads["server:default"]
	res := &paperResult{Version: version, URL: d.URL, SHA256: d.Checksums.SHA256, Build: best.ID}
	if j := java[version]; j > 0 {
		res.Java = strconv.Itoa(j)
	}
	return res, nil
}

// ---------- Mojang (vanilla) ----------

type mojangManifest struct {
	Latest struct {
		Release  string `json:"release"`
		Snapshot string `json:"snapshot"`
	} `json:"latest"`
	Versions []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"versions"`
}

type mojangVersion struct {
	Downloads struct {
		Server *struct {
			SHA1 string `json:"sha1"`
			URL  string `json:"url"`
		} `json:"server"`
	} `json:"downloads"`
	JavaVersion struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion"`
}

func fetchMojangManifest(ctx context.Context) (*mojangManifest, error) {
	var m mojangManifest
	if err := getJSON(ctx, ep().MojangManifest, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

type vanillaResult struct{ Version, URL, SHA1, Java string }

func resolveVanilla(ctx context.Context, version string) (*vanillaResult, error) {
	m, err := fetchMojangManifest(ctx)
	if err != nil {
		return nil, err
	}
	if version == "" || version == "latest" {
		version = m.Latest.Release
	}
	for _, v := range m.Versions {
		if v.ID != version {
			continue
		}
		var mv mojangVersion
		if err := getJSON(ctx, v.URL, &mv); err != nil {
			return nil, err
		}
		if mv.Downloads.Server == nil {
			return nil, fmt.Errorf("minecraft %s has no server download", version)
		}
		res := &vanillaResult{Version: version, URL: mv.Downloads.Server.URL, SHA1: mv.Downloads.Server.SHA1}
		if mv.JavaVersion.MajorVersion > 0 {
			res.Java = strconv.Itoa(mv.JavaVersion.MajorVersion)
		}
		return res, nil
	}
	return nil, fmt.Errorf("minecraft version %q not found", version)
}

// mojangJava returns the Java major version Mojang lists for a Minecraft version ("" if unknown).
func mojangJava(ctx context.Context, version string) string {
	r, err := resolveVanilla(ctx, version)
	if err != nil {
		return ""
	}
	return r.Java
}

// ---------- Fabric ----------

type fabricVersion struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

type fabricResult struct{ Game, Loader, Installer, URL string }

func resolveFabric(ctx context.Context, game, loader string) (*fabricResult, error) {
	base := ep().FabricMeta
	pick := func(path, want string) (string, error) {
		if want != "" && want != "latest" {
			return want, nil
		}
		var vs []fabricVersion
		if err := getJSON(ctx, base+path, &vs); err != nil {
			return "", err
		}
		for _, v := range vs {
			if v.Stable {
				return v.Version, nil
			}
		}
		if len(vs) > 0 {
			return vs[0].Version, nil
		}
		return "", fmt.Errorf("fabric: nothing listed at %s", path)
	}
	g, err := pick("/v2/versions/game", game)
	if err != nil {
		return nil, err
	}
	l, err := pick("/v2/versions/loader", loader)
	if err != nil {
		return nil, err
	}
	i, err := pick("/v2/versions/installer", "")
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/v2/versions/loader/%s/%s/%s/server/jar", base, url.PathEscape(g), url.PathEscape(l), url.PathEscape(i))
	return &fabricResult{Game: g, Loader: l, Installer: i, URL: u}, nil
}

// ---------- Forge ----------

type forgePromos struct {
	Promos map[string]string `json:"promos"`
}

func fetchForgePromos(ctx context.Context) (*forgePromos, error) {
	var p forgePromos
	if err := getJSON(ctx, ep().ForgePromos, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// mcVersions lists Minecraft versions (1.17+, which use the args-file launcher) newest first.
func (p *forgePromos) mcVersions() []string {
	set := map[string]bool{}
	for k := range p.Promos {
		mc := strings.TrimSuffix(strings.TrimSuffix(k, "-latest"), "-recommended")
		if !stableVersionRe.MatchString(mc) {
			continue
		}
		if compareVersions(mc, "1.17") < 0 {
			continue
		}
		set[mc] = true
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sortVersionsDesc(out)
	return out
}

type forgeResult struct{ MC, Forge, Full, InstallerURL string }

func resolveForge(ctx context.Context, mc string) (*forgeResult, error) {
	p, err := fetchForgePromos(ctx)
	if err != nil {
		return nil, err
	}
	if mc == "" || mc == "latest" {
		vs := p.mcVersions()
		if len(vs) == 0 {
			return nil, fmt.Errorf("forge: no versions listed")
		}
		mc = vs[0]
	}
	f := p.Promos[mc+"-recommended"]
	if f == "" {
		f = p.Promos[mc+"-latest"]
	}
	if f == "" {
		return nil, fmt.Errorf("forge: no build for minecraft %s", mc)
	}
	full := mc + "-" + f
	u := fmt.Sprintf("%s/net/minecraftforge/forge/%s/forge-%s-installer.jar", ep().ForgeMaven, full, full)
	return &forgeResult{MC: mc, Forge: f, Full: full, InstallerURL: u}, nil
}

// ---------- Bedrock ----------

type bedrockResult struct{ Version, URL string }

var bedrockVersionRe = regexp.MustCompile(`bedrock-server-([\d.]+)\.zip`)

func resolveBedrock(ctx context.Context, goos string) (*bedrockResult, error) {
	var r struct {
		Result struct {
			Links []struct {
				DownloadType string `json:"downloadType"`
				DownloadURL  string `json:"downloadUrl"`
			} `json:"links"`
		} `json:"result"`
	}
	if err := getJSON(ctx, ep().BedrockLinks, &r); err != nil {
		return nil, err
	}
	want := "serverBedrockLinux"
	if goos == "windows" {
		want = "serverBedrockWindows"
	}
	for _, l := range r.Result.Links {
		if l.DownloadType == want {
			res := &bedrockResult{URL: l.DownloadURL}
			if m := bedrockVersionRe.FindStringSubmatch(path.Base(l.DownloadURL)); m != nil {
				res.Version = m[1]
			}
			return res, nil
		}
	}
	return nil, fmt.Errorf("bedrock: no %s download listed", want)
}

// ---------- Cfx.re (FiveM / RedM) artifacts ----------

type cfxResult struct{ Build, URL string }

func resolveCfx(ctx context.Context, goos, channel string) (*cfxResult, error) {
	plat := "linux"
	if goos == "windows" {
		plat = "win32"
	}
	var r map[string]any
	if err := getJSON(ctx, ep().CfxChangelog+"/"+plat+"/server", &r); err != nil {
		return nil, err
	}
	if channel == "" {
		channel = "recommended"
	}
	switch channel {
	case "recommended", "latest", "optional", "critical":
	default:
		return nil, fmt.Errorf("cfx artifact channel %q must be recommended, latest, optional or critical", channel)
	}
	u, _ := r[channel+"_download"].(string)
	if u == "" {
		return nil, fmt.Errorf("cfx: no %s artifact listed for %s", channel, plat)
	}
	b, _ := r[channel].(string)
	return &cfxResult{Build: b, URL: u}, nil
}

// ---------- version ordering ----------

// compareVersions compares dotted numeric versions ("1.21.11" vs "26.4"); non-numeric parts compare as text.
func compareVersions(a, b string) int {
	pa, pb := strings.FieldsFunc(a, isSep), strings.FieldsFunc(b, isSep)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y string
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		xi, ex := strconv.Atoi(x)
		yi, ey := strconv.Atoi(y)
		switch {
		case ex == nil && ey == nil:
			if xi != yi {
				if xi < yi {
					return -1
				}
				return 1
			}
		case x == "":
			return -1
		case y == "":
			return 1
		default:
			if c := strings.Compare(x, y); c != 0 {
				return c
			}
		}
	}
	return 0
}

func isSep(r rune) bool { return r == '.' || r == '-' || r == '+' }

func sortVersionsDesc(v []string) {
	sort.SliceStable(v, func(i, j int) bool { return compareVersions(v[i], v[j]) > 0 })
}

// ---------- helper resolution ----------

// resolveHelpers fills the dynamic helper values a blueprint references.
// pinnedMC (on update with version "latest") keeps the installed Minecraft version.
func (b *Blueprint) resolveHelpers(ctx context.Context, vars map[string]string, pinnedMC string, logf func(string)) (vals map[string]string, hints map[string]string, err error) {
	vals = map[string]string{}
	hints = map[string]string{}
	uses := func(names ...string) bool {
		for _, n := range names {
			if regexp.MustCompile(`\.` + n + `\b`).MatchString(b.raw) {
				return true
			}
		}
		return false
	}
	version := vars["version"]
	if pinnedMC != "" && (version == "" || version == "latest") {
		version = pinnedMC
	}
	goos := runtime.GOOS

	if uses("paper_url", "paper_sha256", "paper_build") {
		logf("Resolving Paper " + orLatest(version) + "...")
		r, err := resolvePaper(ctx, "paper", version)
		if err != nil {
			return nil, nil, err
		}
		vals["paper_url"], vals["paper_sha256"], vals["paper_build"] = r.URL, r.SHA256, strconv.Itoa(r.Build)
		vals["mc_version"] = r.Version
		if r.Java != "" {
			hints[r.Version] = r.Java
		}
		logf(fmt.Sprintf("Paper %s build %d", r.Version, r.Build))
	}
	if uses("velocity_url", "velocity_sha256", "velocity_version", "velocity_build") {
		v := vars["version"]
		if pinnedMC != "" && (v == "" || v == "latest") {
			v = pinnedMC
		}
		logf("Resolving Velocity " + orLatest(v) + "...")
		r, err := resolvePaper(ctx, "velocity", v)
		if err != nil {
			return nil, nil, err
		}
		vals["velocity_url"], vals["velocity_sha256"], vals["velocity_version"], vals["velocity_build"] = r.URL, r.SHA256, r.Version, strconv.Itoa(r.Build)
		vals["mc_version"] = r.Version // stored as the pinned version for updates
		if r.Java != "" {
			hints[r.Version] = r.Java
		}
		logf(fmt.Sprintf("Velocity %s build %d", r.Version, r.Build))
	}
	if uses("vanilla_url", "vanilla_sha1") {
		logf("Resolving Minecraft " + orLatest(version) + "...")
		r, err := resolveVanilla(ctx, version)
		if err != nil {
			return nil, nil, err
		}
		vals["vanilla_url"], vals["vanilla_sha1"], vals["mc_version"] = r.URL, r.SHA1, r.Version
		if r.Java != "" {
			hints[r.Version] = r.Java
		}
		logf("Minecraft " + r.Version)
	}
	if uses("fabric_url", "fabric_loader", "fabric_installer") {
		logf("Resolving Fabric " + orLatest(version) + "...")
		r, err := resolveFabric(ctx, version, vars["loader_version"])
		if err != nil {
			return nil, nil, err
		}
		vals["fabric_url"], vals["fabric_loader"], vals["fabric_installer"], vals["mc_version"] = r.URL, r.Loader, r.Installer, r.Game
		logf(fmt.Sprintf("Fabric loader %s for Minecraft %s", r.Loader, r.Game))
	}
	if uses("forge_installer_url", "forge_version", "forge_full_version") {
		logf("Resolving Forge " + orLatest(version) + "...")
		r, err := resolveForge(ctx, version)
		if err != nil {
			return nil, nil, err
		}
		vals["forge_installer_url"], vals["forge_version"], vals["forge_full_version"], vals["mc_version"] = r.InstallerURL, r.Forge, r.Full, r.MC
		logf(fmt.Sprintf("Forge %s for Minecraft %s", r.Forge, r.MC))
	}
	if uses("bedrock_url", "bedrock_version") {
		logf("Resolving Bedrock server...")
		r, err := resolveBedrock(ctx, goos)
		if err != nil {
			return nil, nil, err
		}
		vals["bedrock_url"], vals["bedrock_version"] = r.URL, r.Version
		logf("Bedrock " + r.Version)
	}
	if uses("cfx_artifact_url", "cfx_artifact_build") {
		ch := vars["artifact"]
		logf("Resolving Cfx.re server artifact (" + orDefault(ch, "recommended") + ")...")
		r, err := resolveCfx(ctx, goos, ch)
		if err != nil {
			return nil, nil, err
		}
		vals["cfx_artifact_url"], vals["cfx_artifact_build"] = r.URL, r.Build
		logf("Cfx.re artifact build " + r.Build)
	}
	// Java hint for plain Minecraft versions not covered above (fabric, forge).
	if mc := vals["mc_version"]; mc != "" && hints[mc] == "" && b.Requirements.Runtime == "java" && vals["velocity_version"] == "" {
		if j := mojangJava(ctx, mc); j != "" {
			hints[mc] = j
		}
	}
	return vals, hints, nil
}

func orLatest(s string) string { return orDefault(s, "latest") }

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
