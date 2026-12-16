package blueprint

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ErrRuntimeMissing means a runtime (Java, .NET, SteamCMD) is not in the cache yet: run
// install/update or EnsureRuntimes first.
var ErrRuntimeMissing = errors.New("runtime not provisioned")

const completeMarker = ".hostdeck-complete"

// keyed in-process locks so two servers installing at once don't provision the same runtime twice.
var (
	lockMu sync.Mutex
	locks  = map[string]*sync.Mutex{}
)

func lockFor(key string) *sync.Mutex {
	lockMu.Lock()
	defer lockMu.Unlock()
	m, ok := locks[key]
	if !ok {
		m = &sync.Mutex{}
		locks[key] = m
	}
	return m
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// adoptiumArch maps GOARCH to Adoptium / .NET names.
func adoptiumArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "aarch64"
	case "386":
		return "x32"
	default:
		return runtime.GOARCH
	}
}

var javaVersionRe = regexp.MustCompile(`^\d{1,2}$`)

// javaDir is where Temurin <version> for this OS/arch lives in the cache.
func javaDir(cacheDir, version string) string {
	return filepath.Join(cacheDir, "runtimes", fmt.Sprintf("java-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH))
}

// javaPath returns the java executable for version if it is already provisioned.
func javaPath(cacheDir, version string) (string, error) {
	dir := javaDir(cacheDir, version)
	p := filepath.Join(dir, "bin", "java"+exeSuffix())
	if _, err := os.Stat(filepath.Join(dir, completeMarker)); err != nil {
		return "", fmt.Errorf("%w: Java %s", ErrRuntimeMissing, version)
	}
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("%w: Java %s (%s missing)", ErrRuntimeMissing, version, p)
	}
	return p, nil
}

// ensureJava provisions Eclipse Temurin <version> (JRE, or JDK when no JRE is published) into
// the cache and returns the java executable. Already-provisioned versions are reused.
func ensureJava(ctx context.Context, cacheDir, version string, logf func(string), progress func(float64)) (string, error) {
	if !javaVersionRe.MatchString(version) {
		return "", fmt.Errorf("invalid Java version %q", version)
	}
	if p, err := javaPath(cacheDir, version); err == nil {
		logf(fmt.Sprintf("Java %s already provisioned", version))
		return p, nil
	}
	dir := javaDir(cacheDir, version)
	mu := lockFor(dir)
	mu.Lock()
	defer mu.Unlock()
	if p, err := javaPath(cacheDir, version); err == nil {
		return p, nil
	}

	osName := runtime.GOOS
	type asset struct {
		Binary struct {
			Package struct {
				Name     string `json:"name"`
				Link     string `json:"link"`
				Checksum string `json:"checksum"`
			} `json:"package"`
		} `json:"binary"`
		ReleaseName string `json:"release_name"`
	}
	var chosen *asset
	for _, image := range []string{"jre", "jdk"} {
		q := url.Values{"architecture": {adoptiumArch()}, "image_type": {image}, "os": {osName}, "vendor": {"eclipse"}}
		var list []asset
		u := fmt.Sprintf("%s/v3/assets/latest/%s/hotspot?%s", ep().Adoptium, version, q.Encode())
		if err := getJSON(ctx, u, &list); err != nil {
			return "", fmt.Errorf("adoptium: %w", err)
		}
		for i := range list {
			n := list[i].Binary.Package.Name
			if strings.HasSuffix(n, ".zip") || strings.HasSuffix(n, ".tar.gz") {
				chosen = &list[i]
				break
			}
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil {
		return "", fmt.Errorf("no Temurin %s build for %s/%s", version, osName, adoptiumArch())
	}
	pkg := chosen.Binary.Package
	logf(fmt.Sprintf("Downloading Java %s (%s)...", version, chosen.ReleaseName))
	if err := installArchiveDir(ctx, cacheDir, dir, pkg.Link, pkg.Name, checksum{"sha256", pkg.Checksum}, 1, logf, progress); err != nil {
		return "", fmt.Errorf("java %s: %w", version, err)
	}
	p, err := javaPath(cacheDir, version)
	if err != nil {
		return "", err
	}
	logf(fmt.Sprintf("Java %s ready", version))
	return p, nil
}

// installArchiveDir downloads an archive into the cache and extracts it into finalDir atomically
// (temp dir + rename), then writes the completion marker.
func installArchiveDir(ctx context.Context, cacheDir, finalDir, link, name string, sum checksum, strip int, logf func(string), progress func(float64)) error {
	dlDir := filepath.Join(cacheDir, "downloads")
	archive := filepath.Join(dlDir, filepath.Base(name))
	if err := download(ctx, link, archive, downloadOpts{sum: sum, log: logf, progress: scale(progress, 0, 0.85)}); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", finalDir, time.Now().UnixNano())
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	logf("Extracting " + filepath.Base(name) + "...")
	if err := extractArchive(ctx, archive, tmp, tmp, strip, logf); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, completeMarker), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"+link+"\n"), 0o644); err != nil {
		return err
	}
	os.RemoveAll(finalDir) // a half-provisioned leftover without marker
	if err := os.MkdirAll(filepath.Dir(finalDir), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, finalDir); err != nil {
		return err
	}
	os.Remove(archive)
	if progress != nil {
		progress(1)
	}
	return nil
}

// ---------- .NET runtime ----------

func dotnetDir(cacheDir, channel string) string {
	return filepath.Join(cacheDir, "runtimes", fmt.Sprintf("dotnet-%s-%s-%s", channel, runtime.GOOS, runtime.GOARCH))
}

func dotnetPath(cacheDir, channel string) (string, error) {
	dir := dotnetDir(cacheDir, channel)
	if _, err := os.Stat(filepath.Join(dir, completeMarker)); err != nil {
		return "", fmt.Errorf("%w: .NET %s", ErrRuntimeMissing, channel)
	}
	return filepath.Join(dir, "dotnet"+exeSuffix()), nil
}

var dotnetChannelRe = regexp.MustCompile(`^\d+\.\d+$`)

// ensureDotnet provisions the latest .NET runtime of a channel (e.g. "8.0"), SHA-512 verified.
func ensureDotnet(ctx context.Context, cacheDir, channel string, logf func(string), progress func(float64)) (string, error) {
	if !dotnetChannelRe.MatchString(channel) {
		return "", fmt.Errorf("invalid .NET channel %q", channel)
	}
	if p, err := dotnetPath(cacheDir, channel); err == nil {
		logf(".NET " + channel + " already provisioned")
		return p, nil
	}
	dir := dotnetDir(cacheDir, channel)
	mu := lockFor(dir)
	mu.Lock()
	defer mu.Unlock()
	if p, err := dotnetPath(cacheDir, channel); err == nil {
		return p, nil
	}
	var meta struct {
		Releases []struct {
			ReleaseVersion string `json:"release-version"`
			Runtime        *struct {
				Files []struct {
					Name string `json:"name"`
					RID  string `json:"rid"`
					URL  string `json:"url"`
					Hash string `json:"hash"`
				} `json:"files"`
			} `json:"runtime"`
		} `json:"releases"`
	}
	if err := getJSON(ctx, fmt.Sprintf("%s/%s/releases.json", ep().DotnetMetadata, channel), &meta); err != nil {
		return "", fmt.Errorf(".NET metadata: %w", err)
	}
	osRid := "linux"
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		osRid, ext = "win", ".zip"
	}
	rid := osRid + "-" + adoptiumArch()
	if adoptiumArch() == "aarch64" {
		rid = osRid + "-arm64"
	}
	for _, r := range meta.Releases {
		if r.Runtime == nil {
			continue
		}
		for _, f := range r.Runtime.Files {
			if f.RID == rid && strings.HasPrefix(f.Name, "dotnet-runtime") && strings.HasSuffix(f.Name, ext) {
				logf(fmt.Sprintf("Downloading .NET runtime %s...", r.ReleaseVersion))
				name := fmt.Sprintf("dotnet-runtime-%s-%s%s", r.ReleaseVersion, rid, ext)
				if err := installArchiveDir(ctx, cacheDir, dir, f.URL, name, checksum{"sha512", f.Hash}, 0, logf, progress); err != nil {
					return "", fmt.Errorf(".NET %s: %w", channel, err)
				}
				return dotnetPath(cacheDir, channel)
			}
		}
	}
	return "", fmt.Errorf("no .NET %s runtime for %s", channel, rid)
}

// ---------- SteamCMD ----------

// steamMu serializes SteamCMD: one instance per install dir at a time.
var steamMu sync.Mutex

func steamcmdDir(cacheDir string) string { return filepath.Join(cacheDir, "steamcmd") }

func steamcmdExe(cacheDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(steamcmdDir(cacheDir), "steamcmd.exe")
	}
	return filepath.Join(steamcmdDir(cacheDir), "steamcmd.sh")
}

// ensureSteamCMD downloads and bootstraps SteamCMD (its first run self-updates and may exit
// non-zero; that is expected and handled). Caller must hold steamMu.
func ensureSteamCMD(ctx context.Context, cacheDir string, logf func(string)) (string, error) {
	dir := steamcmdDir(cacheDir)
	exe := steamcmdExe(cacheDir)
	if _, err := os.Stat(filepath.Join(dir, completeMarker)); err == nil {
		if _, err := os.Stat(exe); err == nil {
			return exe, nil
		}
	}
	link, name := ep().SteamCMDLinux, "steamcmd_linux.tar.gz"
	if runtime.GOOS == "windows" {
		link, name = ep().SteamCMDWindows, "steamcmd.zip"
	}
	logf("Downloading SteamCMD...")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(cacheDir, "downloads", name)
	if err := download(ctx, link, archive, downloadOpts{log: logf}); err != nil {
		return "", fmt.Errorf("steamcmd: %w", err)
	}
	if err := extractArchive(ctx, archive, dir, dir, 0, logf); err != nil {
		return "", fmt.Errorf("steamcmd: %w", err)
	}
	os.Remove(archive)
	if runtime.GOOS != "windows" {
		os.Chmod(exe, 0o755)
		os.Chmod(filepath.Join(dir, "linux32", "steamcmd"), 0o755)
	}
	logf("Updating SteamCMD (first run)...")
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		code, err := runLogged(ctx, dir, nil, logf, nil, exe, "+quit")
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// Exit code 7 is the normal "updated, restart me" code on first run.
		if err == nil && (code == 0 || code == 7) {
			lastErr = nil
			if code == 0 {
				break
			}
			continue
		}
		lastErr = err
		if err == nil {
			lastErr = fmt.Errorf("steamcmd exited with code %d", code)
		}
	}
	if lastErr != nil {
		if runtime.GOOS == "linux" {
			logf("SteamCMD failed to start. On Debian/Ubuntu install 32-bit libs: sudo dpkg --add-architecture i386 && sudo apt install lib32gcc-s1")
		}
		return "", fmt.Errorf("steamcmd bootstrap: %w", lastErr)
	}
	// A fresh SteamCMD that has never logged in fails its first app_update with
	// "Missing configuration". One anonymous login beforehand fetches the client config.
	logf("Signing SteamCMD in to Steam (first run)...")
	if _, err := runLogged(ctx, dir, nil, logf, nil, exe, "+login", "anonymous", "+quit"); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		logf(fmt.Sprintf("SteamCMD sign-in warm-up failed (%v); continuing", err))
	}
	if err := os.WriteFile(filepath.Join(dir, completeMarker), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return "", err
	}
	logf("SteamCMD ready")
	return exe, nil
}

// scale maps a 0..1 progress callback into [from, to] of an outer callback.
func scale(p func(float64), from, to float64) func(float64) {
	if p == nil {
		return nil
	}
	return func(f float64) {
		if f < 0 {
			f = 0
		}
		if f > 1 {
			f = 1
		}
		p(from + (to-from)*f)
	}
}
