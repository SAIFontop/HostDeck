package blueprint

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ulikunitz/xz"
)

// ---------- helpers ----------

func sha256hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type entry struct {
	name, body string
	mode       int64
	dir        bool
	link       string
}

func makeZip(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.dir {
			if _, err := zw.Create(e.name + "/"); err != nil {
				t.Fatal(err)
			}
			continue
		}
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		mode := os.FileMode(0o644)
		if e.mode != 0 {
			mode = os.FileMode(e.mode)
		}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTar(t *testing.T, entries []entry, compress string) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o644}
		switch {
		case e.dir:
			h.Typeflag, h.Mode = tar.TypeDir, 0o755
		case e.link != "":
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.link
		default:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.body))
			if e.mode != 0 {
				h.Mode = e.mode
			}
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	var out bytes.Buffer
	switch compress {
	case "gz":
		gw := gzip.NewWriter(&out)
		gw.Write(raw.Bytes())
		gw.Close()
	case "xz":
		xw, err := xz.NewWriter(&out)
		if err != nil {
			t.Fatal(err)
		}
		xw.Write(raw.Bytes())
		xw.Close()
	default:
		return raw.Bytes()
	}
	return out.Bytes()
}

// fakeUpstream serves every upstream API the engine knows, with tiny fake artifacts.
type fakeUpstream struct {
	srv       *httptest.Server
	jar       []byte
	jdk       []byte
	requests  atomic.Int64
	adoptHits atomic.Int64
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	t.Helper()
	f := &fakeUpstream{jar: []byte("fake paper jar v2")}
	javaName := "bin/java"
	if runtime.GOOS == "windows" {
		javaName = "bin/java.exe"
	}
	f.jdk = makeZip(t, []entry{{name: "jdk-21.0.5+11-jre", dir: true}, {name: "jdk-21.0.5+11-jre/" + javaName, body: "#!fake java", mode: 0o755}, {name: "jdk-21.0.5+11-jre/release", body: "JAVA_VERSION=21"}})
	if runtime.GOOS != "windows" {
		f.jdk = makeTar(t, []entry{{name: "jdk-21.0.5+11-jre/", dir: true}, {name: "jdk-21.0.5+11-jre/" + javaName, body: "#!fake java", mode: 0o755}}, "gz")
	}
	mux := http.NewServeMux()
	var base string
	mux.HandleFunc("/v3/projects/paper/versions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"versions":[
			{"version":{"id":"1.21.5-rc1","support":{"status":"UNSUPPORTED"},"java":{"version":{"minimum":21}}},"builds":[1]},
			{"version":{"id":"1.21.4","support":{"status":"SUPPORTED"},"java":{"version":{"minimum":21}}},"builds":[10,11]},
			{"version":{"id":"1.20.6","support":{"status":"UNSUPPORTED"},"java":{"version":{"minimum":21}}},"builds":[3]},
			{"version":{"id":"1.9.4","support":{"status":"UNSUPPORTED"},"java":{"version":{"minimum":8}}},"builds":[1]}]}`)
	})
	mux.HandleFunc("/v3/projects/paper/versions/1.21.4/builds", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[
			{"id":12,"channel":"ALPHA","downloads":{"server:default":{"name":"paper-12.jar","checksums":{"sha256":"00"},"url":"%[1]s/files/bad.jar"}}},
			{"id":11,"channel":"STABLE","downloads":{"server:default":{"name":"paper-11.jar","checksums":{"sha256":"%[2]s"},"url":"%[1]s/files/paper.jar"}}},
			{"id":10,"channel":"STABLE","downloads":{"server:default":{"name":"paper-10.jar","checksums":{"sha256":"00"},"url":"%[1]s/files/old.jar"}}}]`, base, sha256hex(f.jar))
	})
	mux.HandleFunc("/files/paper.jar", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "paper.jar", time.Time{}, bytes.NewReader(f.jar))
	})
	mux.HandleFunc("/v3/assets/latest/21/hotspot", func(w http.ResponseWriter, r *http.Request) {
		f.adoptHits.Add(1)
		if r.URL.Query().Get("image_type") != "jre" || r.URL.Query().Get("os") != runtime.GOOS {
			fmt.Fprint(w, `[]`)
			return
		}
		name := "OpenJDK21U-jre.zip"
		if runtime.GOOS != "windows" {
			name = "OpenJDK21U-jre.tar.gz"
		}
		fmt.Fprintf(w, `[{"binary":{"package":{"name":%q,"link":"%s/files/jdk","checksum":%q}},"release_name":"jdk-21.0.5+11"}]`, name, base, sha256hex(f.jdk))
	})
	mux.HandleFunc("/files/jdk", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "jdk", time.Time{}, bytes.NewReader(f.jdk))
	})
	mux.HandleFunc("/mojang/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"latest":{"release":"1.21.4","snapshot":"25w01a"},"versions":[
			{"id":"25w01a","type":"snapshot","url":"%[1]s/mojang/25w01a.json"},
			{"id":"1.21.4","type":"release","url":"%[1]s/mojang/1.21.4.json"},
			{"id":"1.16.5","type":"release","url":"%[1]s/mojang/1.16.5.json"}]}`, base)
	})
	mux.HandleFunc("/mojang/1.21.4.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"downloads":{"server":{"sha1":"abc","url":"%s/files/vanilla.jar"}},"javaVersion":{"majorVersion":21}}`, base)
	})
	mux.HandleFunc("/fabric/v2/versions/game", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"version":"25w01a","stable":false},{"version":"1.21.4","stable":true},{"version":"1.21.3","stable":true}]`)
	})
	mux.HandleFunc("/fabric/v2/versions/loader", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"version":"0.17.0","stable":false},{"version":"0.16.9","stable":true}]`)
	})
	mux.HandleFunc("/fabric/v2/versions/installer", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"version":"1.0.1","stable":true}]`)
	})
	mux.HandleFunc("/forge/promotions_slim.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"promos":{"1.12.2-recommended":"14.23.5.2859","1.20.1-latest":"47.3.0","1.20.1-recommended":"47.2.0","1.21.4-latest":"54.0.1","1.9-latest":"12.16.0.1934"}}`)
	})
	mux.HandleFunc("/bedrock/links", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"result":{"links":[{"downloadType":"serverBedrockWindows","downloadUrl":"https://example.test/bin-win/bedrock-server-1.21.50.7.zip"},{"downloadType":"serverBedrockLinux","downloadUrl":"https://example.test/bin-linux/bedrock-server-1.21.50.7.zip"}]}}`)
	})
	cfx := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"recommended":"12345","latest":"12400","recommended_download":"https://cfx.test/rec/%[1]s","latest_download":"https://cfx.test/latest/%[1]s","optional_download":"x","critical_download":"y"}`, name)
		}
	}
	mux.HandleFunc("/cfx/win32/server", cfx("server.zip"))
	mux.HandleFunc("/cfx/linux/server", cfx("fx.tar.xz"))
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		mux.ServeHTTP(w, r)
	}))
	base = f.srv.URL
	prev := SetEndpoints(Endpoints{
		PaperFill:      base,
		MojangManifest: base + "/mojang/manifest.json",
		FabricMeta:     base + "/fabric",
		ForgePromos:    base + "/forge/promotions_slim.json",
		ForgeMaven:     base + "/maven",
		BedrockLinks:   base + "/bedrock/links",
		CfxChangelog:   base + "/cfx",
		Adoptium:       base,
		DotnetMetadata: base + "/dotnet",
	})
	t.Cleanup(func() {
		SetEndpoints(prev)
		f.srv.Close()
		optCache.mu.Lock()
		optCache.m = map[string]optEntry{}
		optCache.mu.Unlock()
	})
	return f
}

// ---------- resolvers ----------

func TestResolvers(t *testing.T) {
	newFakeUpstream(t)
	ctx := context.Background()

	p, err := resolvePaper(ctx, "paper", "latest")
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != "1.21.4" || p.Build != 11 || !strings.HasSuffix(p.URL, "/files/paper.jar") || p.Java != "21" {
		t.Errorf("paper latest = %+v", p)
	}
	if _, err := resolvePaper(ctx, "paper", "9.9.9"); err == nil {
		t.Error("unknown paper version should fail")
	}

	v, err := resolveVanilla(ctx, "latest")
	if err != nil || v.Version != "1.21.4" || v.SHA1 != "abc" || v.Java != "21" {
		t.Errorf("vanilla = %+v, %v", v, err)
	}

	fb, err := resolveFabric(ctx, "latest", "latest")
	if err != nil || fb.Game != "1.21.4" || fb.Loader != "0.16.9" || !strings.HasSuffix(fb.URL, "/v2/versions/loader/1.21.4/0.16.9/1.0.1/server/jar") {
		t.Errorf("fabric = %+v, %v", fb, err)
	}

	fg, err := resolveForge(ctx, "latest")
	if err != nil || fg.MC != "1.21.4" || fg.Full != "1.21.4-54.0.1" || !strings.HasSuffix(fg.InstallerURL, "/net/minecraftforge/forge/1.21.4-54.0.1/forge-1.21.4-54.0.1-installer.jar") {
		t.Errorf("forge latest = %+v, %v", fg, err)
	}
	fg, err = resolveForge(ctx, "1.20.1")
	if err != nil || fg.Forge != "47.2.0" {
		t.Errorf("forge 1.20.1 should prefer recommended: %+v, %v", fg, err)
	}

	br, err := resolveBedrock(ctx, "linux")
	if err != nil || br.Version != "1.21.50.7" || !strings.Contains(br.URL, "bin-linux") {
		t.Errorf("bedrock = %+v, %v", br, err)
	}
	br, _ = resolveBedrock(ctx, "windows")
	if !strings.Contains(br.URL, "bin-win") {
		t.Errorf("bedrock windows = %+v", br)
	}

	cx, err := resolveCfx(ctx, "windows", "")
	if err != nil || cx.URL != "https://cfx.test/rec/server.zip" || cx.Build != "12345" {
		t.Errorf("cfx = %+v, %v", cx, err)
	}
	cx, _ = resolveCfx(ctx, "linux", "latest")
	if cx.URL != "https://cfx.test/latest/fx.tar.xz" {
		t.Errorf("cfx linux latest = %+v", cx)
	}
	if _, err := resolveCfx(ctx, "linux", "evil"); err == nil {
		t.Error("bad cfx channel accepted")
	}

	opts, err := ResolveOptions(ctx, "papermc")
	if err != nil || strings.Join(opts, ",") != "latest,1.21.4,1.20.6,1.9.4" {
		t.Errorf("papermc options = %v, %v", opts, err)
	}
	opts, _ = ResolveOptions(ctx, "forge")
	if strings.Join(opts, ",") != "latest,1.21.4,1.20.1" {
		t.Errorf("forge options = %v", opts)
	}
	opts, _ = ResolveOptions(ctx, "vanilla")
	if strings.Join(opts, ",") != "latest,1.21.4,1.16.5" {
		t.Errorf("vanilla options = %v", opts)
	}
	opts, _ = ResolveOptions(ctx, "fabric")
	if strings.Join(opts, ",") != "latest,1.21.4,1.21.3" {
		t.Errorf("fabric options = %v", opts)
	}
	if _, err := ResolveOptions(ctx, "nope"); err == nil {
		t.Error("unknown source accepted")
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.21.11", "1.21.9", 1}, {"26.1", "1.21.11", 1}, {"1.21", "1.21.1", -1}, {"1.20.1", "1.20.1", 0}, {"4.4.0", "3.4.0", 1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%s,%s)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

// ---------- templates ----------

func TestTemplates(t *testing.T) {
	data := map[string]any{"port_game": 25565, "mem": 4096, "name": "A B", "flag": "true", "empty": ""}
	cases := map[string]string{
		"-Xmx{{ .mem }}M":                         "-Xmx4096M",
		"{{ add .port_game 1 }}":                  "25566",
		`{{ default "x" .empty }}`:                "x",
		"{{ if bool .flag }}yes{{ end }}":         "yes",
		`{{ replace "\\" "/" "C:\\a\\b" }}`:       "C:/a/b",
		"{{ javaFor \"1.16.5\" }}":                "8",
		"{{ javaFor \"1.18.2\" }}":                "17",
		"{{ javaFor \"1.20.4\" }}":                "17",
		"{{ javaFor \"1.20.6\" }}":                "21",
		"{{ javaFor \"26.2\" }}":                  "25",
		"{{ javaFor \"1.21.4\" }}":                "99", // hint wins
		"plain":                                   "plain",
		"{{ upper .name }}":                       "A B",
		`{{ if eq .name "A B" }}+exec{{ end }}`:   "+exec",
		`{{ if eq .name "other" }}+exec{{ end }}`: "",
	}
	for src, want := range cases {
		got, err := render(src, data, map[string]string{"1.21.4": "99"})
		if err != nil || got != want {
			t.Errorf("render(%q) = %q, %v; want %q", src, got, err, want)
		}
	}
	if _, err := render("{{ .missing }}", data, nil); err == nil {
		t.Error("missing key should fail")
	}
	if got := splitArgs(`-port 27015 -name "My server" '' x`); strings.Join(got, "|") != "-port|27015|-name|My server||x" {
		t.Errorf("splitArgs = %q", got)
	}
}

// ---------- validation ----------

const minimalBP = `
id: test-game
name: Test
category: other
description: test
icon: test
os: [linux, windows]
ports:
  - { name: game, default: 1234 }
install:
  - file: { path: a.txt, content: "port={{ .port_game }}" }
start:
  linux: { exe: run.sh }
  windows: { exe: run.exe }
`

func TestParseValid(t *testing.T) {
	b, err := Parse([]byte(minimalBP))
	if err != nil {
		t.Fatal(err)
	}
	if b.Stop.TimeoutSec != 30 || b.Ports[0].Protocol != "tcp" || b.Requirements.Runtime != "none" {
		t.Errorf("defaults not applied: %+v %+v", b.Stop, b.Ports)
	}
}

func TestParseInvalid(t *testing.T) {
	cases := map[string]struct{ from, to string }{
		"unknown field":      {"icon: test", "icon: test\nbogus: 1"},
		"bad id":             {"id: test-game", "id: Test_Game"},
		"bad category":       {"category: other", "category: arcade"},
		"bad os":             {"os: [linux, windows]", "os: [linux, macos]"},
		"two fields in step": {`  - file: { path: a.txt, content: "port={{ .port_game }}" }`, `  - { file: { path: a.txt }, run: { linux: ls } }`},
		"empty step":         {`  - file: { path: a.txt, content: "port={{ .port_game }}" }`, `  - {}`},
		"bad port name":      {"name: game, default: 1234", "name: Game-Port, default: 1234"},
		"port range":         {"name: game, default: 1234", "name: game, default: 70000"},
		"bad protocol":       {"name: game, default: 1234", "name: game, default: 1234, protocol: sctp"},
		"unknown template":   {"port={{ .port_game }}", "port={{ .port_gmae }}"},
		"bad template":       {"port={{ .port_game }}", "port={{ .port_game "},
		"abs path":           {"path: a.txt", "path: /etc/passwd"},
		"escaping path":      {"path: a.txt", "path: ../../x"},
		"missing exe":        {"windows: { exe: run.exe }", "windows: { exe: \"\" }"},
		"bad ready regex":    {"windows: { exe: run.exe }", "windows: { exe: run.exe }\n  readyPattern: '(['"},
		"steamcmd w/o req":   {`  - file: { path: a.txt, content: "port={{ .port_game }}" }`, `  - steamcmd: { app: "1" }`},
		"two documents":      {"windows: { exe: run.exe }", "windows: { exe: run.exe }\n---\nid: x"},
		"set bad format":     {`  - file: { path: a.txt, content: "port={{ .port_game }}" }`, `  - set: { path: a, format: yaml, values: { a: b } }`},
	}
	for name, c := range cases {
		src := strings.Replace(minimalBP, c.from, c.to, 1)
		if src == minimalBP {
			t.Fatalf("%s: replacement did not apply", name)
		}
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	dup := minimalBP + `variables:
  - { key: v, label: V, type: text }
  - { key: v, label: V2, type: text }
keys:
  - { id: k, label: K, url: "https://x.test", pattern: "([" }
agreements:
  - { id: a, label: A, url: "ftp://x" }
`
	_, err := Parse([]byte(dup))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{`variable "v" collides`, "pattern", "url"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
}

func TestLoadDuplicateIDs(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(minimalBP), 0o644)
	os.WriteFile(filepath.Join(dir, "b.yaml"), []byte(minimalBP), 0o644)
	os.WriteFile(filepath.Join(dir, "c.yaml"), []byte("id: [broken"), 0o644)
	bps, err := Load(os.DirFS(dir))
	if err == nil || !strings.Contains(err.Error(), "duplicate") || !strings.Contains(err.Error(), "c.yaml") {
		t.Errorf("err = %v", err)
	}
	if len(bps) != 1 {
		t.Errorf("valid blueprints should still load, got %d", len(bps))
	}
}

func TestValidateInput(t *testing.T) {
	b, err := Parse([]byte(minimalBP + `variables:
  - { key: version, label: Version, type: select, default: latest, optionsFrom: papermc }
  - { key: mode, label: Mode, type: select, default: a, options: [a, b] }
  - { key: players, label: Players, type: number, default: "10" }
  - { key: pw, label: Password, type: password, required: true }
  - { key: on, label: On, type: boolean, default: "true" }
agreements:
  - { id: eula, label: EULA, url: "https://x.test", required: true }
keys:
  - { id: lic, label: License, url: "https://x.test", required: true, pattern: '^cfxk_\w+$' }
`))
	if err != nil {
		t.Fatal(err)
	}
	err = b.ValidateInput(map[string]string{"mode": "c", "players": "ten", "version": "1.21;rm", "on": "yes", "pw": ""}, nil, map[string]string{"lic": "nope"})
	var ie *InputError
	if !errors.As(err, &ie) {
		t.Fatalf("want InputError, got %v", err)
	}
	for _, f := range []string{"mode", "players", "version", "on", "pw", "agreement:eula", "key:lic"} {
		if _, ok := ie.Fields[f]; !ok {
			t.Errorf("missing field error for %s (%v)", f, ie.Fields)
		}
	}
	if err := b.ValidateInput(map[string]string{"pw": "x"}, map[string]bool{"eula": true}, map[string]string{"lic": "cfxk_abc"}); err != nil {
		t.Errorf("valid input rejected: %v", err)
	}
	if err := b.ValidateInput(map[string]string{"pw": "x\nmotd=evil"}, map[string]bool{"eula": true}, map[string]string{"lic": "cfxk_abc"}); err == nil {
		t.Error("newline in a variable must be rejected")
	}
}

// ---------- path jail ----------

func TestJailPath(t *testing.T) {
	root := t.TempDir()
	ok := []string{"a.txt", "dir/b.txt", ".", "", "x/../y", "./world"}
	for _, p := range ok {
		got, err := JailPath(root, p)
		if err != nil || !within(root, got) {
			t.Errorf("JailPath(%q) = %q, %v", p, got, err)
		}
	}
	bad := []string{"../x", "a/../../x", "/etc/passwd", `\windows`, "C:/x", `..\x`}
	for _, p := range bad {
		if _, err := JailPath(root, p); err == nil {
			t.Errorf("JailPath(%q) should fail", p)
		}
	}
	// A symlink pointing outside must not be followed.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "evil")); err == nil {
		if _, err := JailPath(root, "evil/file.txt"); !errors.Is(err, ErrPathEscape) {
			t.Errorf("symlink escape not caught: %v", err)
		}
	} else {
		t.Logf("symlinks unavailable (%v), skipping symlink case", err)
	}
}

// ---------- set formats ----------

func TestSetFormats(t *testing.T) {
	props, _ := applySet("properties", "#Minecraft server properties\r\nserver-port=25565\r\nmotd=old\r\n", map[string]string{"server-port": "25570", "max-players": "5", "motd": `C:\x`})
	if props != "#Minecraft server properties\r\nserver-port=25570\r\nmotd=C:\\x\r\nmax-players=5\r\n" {
		t.Errorf("properties:\n%q", props)
	}

	cfg, _ := applySet("cfg", "endpoint_add_tcp \"0.0.0.0:30120\"\nsv_licenseKey changeme\nsets sv_projectName \"x\"\n# sv_hostname commented\n", map[string]string{
		"!endpoint_add_tcp": "0.0.0.0:30130", "sv_licenseKey": "cfxk_1", "sv_projectName": `My "Srv"`, "sv_maxclients": "10", "!endpoint_add_udp": "0.0.0.0:30130",
	})
	wantCfg := "endpoint_add_tcp \"0.0.0.0:30130\"\nsv_licenseKey \"cfxk_1\"\nsets sv_projectName \"My \\\"Srv\\\"\"\n# sv_hostname commented\nendpoint_add_udp \"0.0.0.0:30130\"\nset sv_maxclients \"10\"\n"
	if cfg != wantCfg {
		t.Errorf("cfg:\n%s\nwant:\n%s", cfg, wantCfg)
	}

	ini, _ := applySet("ini", "top=1\n[/Script/Engine.GameSession]\nMaxPlayers=10\n\n[Other]\nA=1\n", map[string]string{
		"/Script/Engine.GameSession.MaxPlayers": "20", "Other.B": "2", "New.C": "3", "top": "9", "top2": "8",
	})
	wantINI := "top=9\ntop2=8\n[/Script/Engine.GameSession]\nMaxPlayers=20\n\n[Other]\nA=1\nB=2\n\n[New]\nC=3\n"
	if ini != wantINI {
		t.Errorf("ini:\n%s\nwant:\n%s", ini, wantINI)
	}

	js, err := applySet("json", `{"name":"old","keep":[1,2],"gameSettings":{"a":1}}`, map[string]string{"name": "New", "queryPort": "15637", "gameSettings.b": "true", "pw": "007x"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal([]byte(js), &m)
	if m["name"] != "New" || m["queryPort"] != float64(15637) || m["pw"] != "007x" || m["gameSettings"].(map[string]any)["b"] != true || m["gameSettings"].(map[string]any)["a"] != float64(1) || len(m["keep"].([]any)) != 2 {
		t.Errorf("json: %s", js)
	}

	toml, _ := applySet("toml", "bind = \"0.0.0.0:25577\"\n[servers]\nlobby = \"127.0.0.1:30066\"\n", map[string]string{"bind": "0.0.0.0:25600", "servers.lobby": "127.0.0.1:1", "online-mode": "true"})
	if toml != "bind = \"0.0.0.0:25600\"\nonline-mode = true\n[servers]\nlobby = \"127.0.0.1:1\"\n" {
		t.Errorf("toml:\n%s", toml)
	}

	xml, _ := applySet("xml-property", "<?xml version=\"1.0\"?>\n<ServerSettings>\n\t<property name=\"ServerPort\" value=\"26900\"/>\n</ServerSettings>\n", map[string]string{"ServerPort": "27000", "ServerName": "A & B"})
	if !strings.Contains(xml, `name="ServerPort" value="27000"`) || !strings.Contains(xml, `<property name="ServerName" value="A &amp; B"/>`+"\n</ServerSettings>") {
		t.Errorf("xml:\n%s", xml)
	}
}

// ---------- download ----------

func TestDownloadResumeAndChecksum(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MiB
	var ranged atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranged.Add(1)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("no user agent")
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(body))
	}))
	defer srv.Close()
	dir := t.TempDir()
	dest := filepath.Join(dir, "sub", "file.bin")
	os.MkdirAll(filepath.Dir(dest), 0o755)
	os.WriteFile(dest+".part", body[:300000], 0o644) // interrupted earlier attempt

	var lastProgress float64
	var logs []string
	err := download(context.Background(), srv.URL+"/f", dest, downloadOpts{
		sum: checksum{"sha256", sha256hex(body)}, log: func(s string) { logs = append(logs, s) }, progress: func(f float64) { lastProgress = f },
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, body) {
		t.Fatal("content mismatch after resume")
	}
	if ranged.Load() != 1 {
		t.Errorf("expected one ranged request, got %d", ranged.Load())
	}
	if lastProgress != 1 {
		t.Errorf("progress ended at %v", lastProgress)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Error(".part left behind")
	}
	if !strings.Contains(strings.Join(logs, "\n"), "Resuming") {
		t.Errorf("no resume log: %v", logs)
	}

	// Wrong checksum: error, nothing at dest.
	dest2 := filepath.Join(dir, "bad.bin")
	err = download(context.Background(), srv.URL+"/f", dest2, downloadOpts{sum: checksum{"sha256", strings.Repeat("0", 64)}})
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("want checksum error, got %v", err)
	}
	if _, err := os.Stat(dest2); !os.IsNotExist(err) {
		t.Error("bad download must not land at dest")
	}

	// 404 is permanent (no retries).
	if err := download(context.Background(), srv.URL+"/missing", dest2, downloadOpts{}); err == nil {
		// ServeContent serves the same body for any path; use a dedicated 404 server.
		srv404 := httptest.NewServer(http.NotFoundHandler())
		defer srv404.Close()
		start := time.Now()
		if err := download(context.Background(), srv404.URL, dest2, downloadOpts{}); err == nil || time.Since(start) > 2*time.Second {
			t.Errorf("404 should fail fast: %v", err)
		}
	}
}

func TestDownloadCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000000")
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := download(ctx, srv.URL, filepath.Join(t.TempDir(), "x"), downloadOpts{})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("cancel: err=%v after %v", err, time.Since(start))
	}
}

// ---------- extract ----------

func TestExtractFormats(t *testing.T) {
	entries := []entry{{name: "top/", dir: true}, {name: "top/run.sh", body: "#!/bin/sh\necho hi\n", mode: 0o755}, {name: "top/data/a.txt", body: "A"}}
	tarEntries := append(entries, entry{name: "top/link", link: "run.sh"}, entry{name: "top/badlink", link: "../../../etc/passwd"})
	archives := map[string][]byte{
		"a.zip":    makeZip(t, entries),
		"a.tar.gz": makeTar(t, tarEntries, "gz"),
		"a.tar.xz": makeTar(t, tarEntries, "xz"),
		"a.tar":    makeTar(t, tarEntries, ""),
		"noext":    makeTar(t, tarEntries, "xz"), // detected by magic bytes
	}
	for name, data := range archives {
		root := t.TempDir()
		arch := filepath.Join(root, name)
		os.WriteFile(arch, data, 0o644)
		if err := extractArchive(context.Background(), arch, filepath.Join(root, "out"), root, 1, nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, err := os.ReadFile(filepath.Join(root, "out", "data", "a.txt"))
		if err != nil || string(b) != "A" {
			t.Errorf("%s: a.txt = %q, %v", name, b, err)
		}
		if runtime.GOOS != "windows" {
			st, _ := os.Stat(filepath.Join(root, "out", "run.sh"))
			if st.Mode()&0o100 == 0 {
				t.Errorf("%s: exec bit lost", name)
			}
			if strings.HasPrefix(name, "a.tar") {
				if l, err := os.Readlink(filepath.Join(root, "out", "link")); err != nil || l != "run.sh" {
					t.Errorf("%s: safe symlink not created: %q %v", name, l, err)
				}
				if _, err := os.Lstat(filepath.Join(root, "out", "badlink")); err == nil {
					t.Errorf("%s: escaping symlink was created", name)
				}
			}
		}
	}
	// zip-slip
	root := t.TempDir()
	evil := filepath.Join(root, "evil.zip")
	os.WriteFile(evil, makeZip(t, []entry{{name: "../../escape.txt", body: "x"}}), 0o644)
	sub := filepath.Join(root, "server")
	os.MkdirAll(sub, 0o755)
	err := extractArchive(context.Background(), evil, sub, sub, 0, nil)
	if !errors.Is(err, ErrPathEscape) {
		t.Errorf("zip-slip not rejected: %v", err)
	}
}

// ---------- full install / start / update against the fake upstream ----------

const paperLikeBP = `
id: paper-test
name: Paper test
category: minecraft
description: test
icon: mc
os: [linux, windows]
requirements:
  runtime: java
  javaVersion: "{{ javaFor .mc_version }}"
  recommendedMemoryMB: 2048
variables:
  - { key: version, label: Version, type: select, default: latest, optionsFrom: papermc }
  - { key: motd, label: MOTD, type: text, default: "hello" }
  - { key: extra, label: Extra, type: text, default: "" }
agreements:
  - id: minecraft_eula
    label: EULA
    url: https://aka.ms/MinecraftEULA
    required: true
    write: { file: eula.txt, content: "eula=true\n" }
ports:
  - { name: game, default: 25565 }
install:
  - download: { url: "{{ .paper_url }}", to: server.jar, sha256: "{{ .paper_sha256 }}" }
  - set: { path: server.properties, format: properties, values: { server-port: "{{ .port_game }}", motd: "{{ .motd }}" } }
  - file: { path: world/level.dat, content: "fresh world" }
  - run: { linux: "echo installed > marker.txt", windows: "echo installed> marker.txt" }
start:
  linux:   { exe: "{{ .java }}", args: ["-Xms{{ .mem_half }}M", "-Xmx{{ .mem }}M", "-jar", "server.jar", "nogui", '{{ if .extra }}--extra{{ end }}', "...{{ .extra }}"] }
  windows: { exe: "{{ .java }}", args: ["-Xms{{ .mem_half }}M", "-Xmx{{ .mem }}M", "-jar", "server.jar", "nogui", '{{ if .extra }}--extra{{ end }}', "...{{ .extra }}"] }
  env: { MC_PORT: "{{ .port_game }}" }
  readyPattern: 'Done'
update:
  steps:
    - download: { url: "{{ .paper_url }}", to: server.jar, sha256: "{{ .paper_sha256 }}" }
    - file: { path: world/level.dat, content: "update must not clobber this", overwrite: true }
  preserve: [world, server.properties]
`

func TestInstallStartUpdate(t *testing.T) {
	up := newFakeUpstream(t)
	b, err := Parse([]byte(paperLikeBP))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	var logs []string
	var progress []float64
	c := Context{
		ServerDir:  filepath.Join(tmp, "servers", "s1"),
		CacheDir:   filepath.Join(tmp, "cache"),
		Vars:       map[string]string{"motd": "My Server"},
		Ports:      map[string]int{"game": 25600},
		Agreements: map[string]bool{"minecraft_eula": true},
		MemoryMB:   3072,
		Log:        func(s string) { logs = append(logs, s) },
		Progress:   func(f float64) { progress = append(progress, f) },
	}

	// EULA required.
	c2 := c
	c2.Agreements = nil
	if err := b.RunInstall(context.Background(), c2); err == nil {
		t.Fatal("install without the EULA must fail")
	}

	if err := b.RunInstall(context.Background(), c); err != nil {
		t.Fatalf("install: %v\n%s", err, strings.Join(logs, "\n"))
	}
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(c.ServerDir, p))
		return string(b)
	}
	if read("server.jar") != string(up.jar) {
		t.Error("server.jar not downloaded")
	}
	if read("eula.txt") != "eula=true\n" {
		t.Errorf("eula = %q", read("eula.txt"))
	}
	if !strings.Contains(read("server.properties"), "server-port=25600") || !strings.Contains(read("server.properties"), "motd=My Server") {
		t.Errorf("server.properties = %q", read("server.properties"))
	}
	if !strings.Contains(read("marker.txt"), "installed") {
		t.Errorf("run step did not run: %q", read("marker.txt"))
	}
	if len(progress) == 0 || progress[len(progress)-1] != 1 {
		t.Errorf("progress = %v", progress)
	}
	var st installState
	json.Unmarshal([]byte(read(".hostdeck/blueprint.json")), &st)
	if st.JavaVersion != "21" || st.Resolved["mc_version"] != "1.21.4" {
		t.Errorf("state = %+v", st)
	}

	l, err := b.ResolveStart(c)
	if err != nil {
		t.Fatal(err)
	}
	wantJava := filepath.Join(c.CacheDir, "runtimes", fmt.Sprintf("java-21-%s-%s", runtime.GOOS, runtime.GOARCH), "bin", "java"+exeSuffix())
	if abs, _ := filepath.Abs(wantJava); l.Exe != abs {
		t.Errorf("exe = %q want %q", l.Exe, abs)
	}
	if strings.Join(l.Args, " ") != "-Xms1536M -Xmx3072M -jar server.jar nogui" {
		t.Errorf("args = %q", l.Args)
	}
	if abs, _ := filepath.Abs(c.ServerDir); l.Dir != abs || len(l.Env) != 1 || l.Env[0] != "MC_PORT=25600" {
		t.Errorf("launch = %+v", l)
	}
	c.Vars["extra"] = `--a "b c"`
	l, _ = b.ResolveStart(c)
	if strings.Join(l.Args[len(l.Args)-3:], "|") != "--extra|--a|b c" {
		t.Errorf("expanded args = %q", l.Args)
	}

	// Java is reused from the cache on a second install.
	hits := up.adoptHits.Load()
	c3 := c
	c3.ServerDir = filepath.Join(tmp, "servers", "s2")
	if err := b.RunInstall(context.Background(), c3); err != nil {
		t.Fatal(err)
	}
	if up.adoptHits.Load() != hits {
		t.Error("java was provisioned twice")
	}

	// Update: preserved paths survive, new jar is fetched.
	os.WriteFile(filepath.Join(c.ServerDir, "world", "level.dat"), []byte("player progress"), 0o644)
	os.WriteFile(filepath.Join(c.ServerDir, "server.properties"), []byte("custom=1\n"), 0o644)
	os.WriteFile(filepath.Join(c.ServerDir, "server.jar"), []byte("old"), 0o644)
	if err := b.RunUpdate(context.Background(), c); err != nil {
		t.Fatalf("update: %v", err)
	}
	if read("world/level.dat") != "player progress" || read("server.properties") != "custom=1\n" {
		t.Errorf("preserve failed: %q / %q", read("world/level.dat"), read("server.properties"))
	}
	if read("server.jar") != string(up.jar) {
		t.Error("update did not replace server.jar")
	}
	if _, err := os.Stat(c.ServerDir + ".hd-preserve"); !os.IsNotExist(err) {
		t.Error("preserve folder left behind")
	}

	// Cache wiped: ResolveStart reports a missing runtime, EnsureRuntimes fixes it.
	os.RemoveAll(filepath.Join(c.CacheDir, "runtimes"))
	if _, err := b.ResolveStart(c); !errors.Is(err, ErrRuntimeMissing) {
		t.Errorf("want ErrRuntimeMissing, got %v", err)
	}
	if err := b.EnsureRuntimes(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ResolveStart(c); err != nil {
		t.Errorf("after EnsureRuntimes: %v", err)
	}
}

func TestPreserveRecoversInterruptedUpdate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "srv")
	os.MkdirAll(filepath.Join(root, "world"), 0o755)
	os.WriteFile(filepath.Join(root, "world", "level.dat"), []byte("precious"), 0o644)
	restore, err := preserveOut(root, []string{"world", "nothing-*"}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	_ = restore // simulate a crash: restore never runs
	if _, err := os.Stat(filepath.Join(root, "world")); !os.IsNotExist(err) {
		t.Fatal("world should be moved out")
	}
	os.MkdirAll(filepath.Join(root, "world"), 0o755) // the half-done update made a new one
	// Next update recovers first.
	restore2, err := preserveOut(root, nil, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	restore2()
	b, _ := os.ReadFile(filepath.Join(root, "world", "level.dat"))
	if string(b) != "precious" {
		t.Errorf("recovered = %q", b)
	}
}

func TestInstallCancelled(t *testing.T) {
	newFakeUpstream(t)
	b, _ := Parse([]byte(paperLikeBP))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := b.RunInstall(ctx, Context{ServerDir: t.TempDir(), CacheDir: t.TempDir(), Agreements: map[string]bool{"minecraft_eula": true}})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("want context.Canceled, got %v", err)
	}
}

func TestUnsupportedOS(t *testing.T) {
	other := "linux"
	if runtime.GOOS == "linux" {
		other = "windows"
	}
	src := strings.Replace(minimalBP, "os: [linux, windows]", "os: ["+other+"]", 1)
	b, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.RunInstall(context.Background(), Context{ServerDir: t.TempDir(), CacheDir: t.TempDir()}); !errors.Is(err, ErrUnsupportedOS) {
		t.Errorf("got %v", err)
	}
	if _, err := b.ResolveStart(Context{ServerDir: t.TempDir()}); !errors.Is(err, ErrUnsupportedOS) {
		t.Errorf("got %v", err)
	}
}

func TestStepsJailed(t *testing.T) {
	newFakeUpstream(t)
	src := strings.Replace(minimalBP, `path: a.txt, content: "port={{ .port_game }}"`, `path: "{{ .target }}", content: "x"`, 1) + `variables:
  - { key: target, label: T, type: text, default: "../outside.txt" }
`
	b, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	err = b.RunInstall(context.Background(), Context{ServerDir: filepath.Join(dir, "srv"), CacheDir: filepath.Join(dir, "cache")})
	if !errors.Is(err, ErrPathEscape) {
		t.Errorf("want ErrPathEscape, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "outside.txt")); err == nil {
		t.Error("file written outside the server dir")
	}
}
