package blueprint

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func (s Step) kind() string {
	switch {
	case s.Download != nil:
		return "download"
	case s.SteamCMD != nil:
		return "steamcmd"
	case s.Extract != nil:
		return "extract"
	case s.File != nil:
		return "file"
	case s.Set != nil:
		return "set"
	case s.Run != nil:
		return "run"
	}
	return "empty"
}

func (e *runEnv) r(s string) (string, error) { return render(s, e.data, e.hints) }

// path renders a template path and jails it to the server dir.
func (e *runEnv) path(s string) (string, error) {
	p, err := e.r(s)
	if err != nil {
		return "", err
	}
	return JailPath(e.root, p)
}

func (e *runEnv) runStep(ctx context.Context, s Step, prog func(float64)) error {
	switch {
	case s.Download != nil:
		return e.stepDownload(ctx, s.Download, prog)
	case s.SteamCMD != nil:
		return e.stepSteamCMD(ctx, s.SteamCMD, prog)
	case s.Extract != nil:
		return e.stepExtract(ctx, s.Extract)
	case s.File != nil:
		return e.stepFile(s.File)
	case s.Set != nil:
		return e.stepSet(s.Set)
	case s.Run != nil:
		return e.stepRun(ctx, s.Run)
	}
	return errors.New("empty step")
}

func (e *runEnv) stepDownload(ctx context.Context, d *DownloadStep, prog func(float64)) error {
	u, err := e.r(d.URL)
	if err != nil {
		return err
	}
	u = strings.TrimSpace(u)
	pu, err := url.Parse(u)
	if err != nil || (pu.Scheme != "https" && pu.Scheme != "http") || pu.Host == "" {
		return fmt.Errorf("invalid download url %q", u)
	}
	dest, err := e.path(d.To)
	if err != nil {
		return err
	}
	var sum checksum
	if d.SHA256 != "" {
		h, err := e.r(d.SHA256)
		if err != nil {
			return err
		}
		sum = checksum{"sha256", strings.TrimSpace(h)}
	}
	if sum.empty() && d.SHA1 != "" {
		h, err := e.r(d.SHA1)
		if err != nil {
			return err
		}
		sum = checksum{"sha1", strings.TrimSpace(h)}
	}
	e.logf(fmt.Sprintf("Downloading %s from %s", path.Base(pu.Path), pu.Host))
	return download(ctx, u, dest, downloadOpts{sum: sum, log: e.logf, progress: prog})
}

var (
	steamProgressRe = regexp.MustCompile(`progress: ([\d.]+)`)
	steamAppRe      = regexp.MustCompile(`^\d+$`)
	steamBetaRe     = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

func (e *runEnv) stepSteamCMD(ctx context.Context, s *SteamCMDStep, prog func(float64)) error {
	app, err := e.r(s.App)
	if err != nil {
		return err
	}
	app = strings.TrimSpace(app)
	if !steamAppRe.MatchString(app) {
		return fmt.Errorf("steam app id %q must be a number", app)
	}
	beta, err := e.r(s.Beta)
	if err != nil {
		return err
	}
	beta = strings.TrimSpace(beta)
	if beta != "" && !steamBetaRe.MatchString(beta) {
		return fmt.Errorf("invalid beta branch %q", beta)
	}
	cache, _ := filepath.Abs(e.c.CacheDir)

	steamMu.Lock()
	defer steamMu.Unlock()
	exe, err := ensureSteamCMD(ctx, cache, e.logf)
	if err != nil {
		return err
	}
	args := []string{"+force_install_dir", e.root, "+login", "anonymous", "+app_update", app}
	if beta != "" {
		args = append(args, "-beta", beta)
	}
	if s.Validate {
		args = append(args, "validate")
	}
	args = append(args, "+quit")
	e.logf(fmt.Sprintf("SteamCMD: installing app %s%s", app, map[bool]string{true: " (beta " + beta + ")", false: ""}[beta != ""]))

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			if strings.Contains(lastErr.Error(), "Missing configuration") {
				// Normal on a SteamCMD that has not fetched Steam's config yet; the next run works.
				e.logf(fmt.Sprintf("SteamCMD: Steam's config was not loaded yet, trying again (attempt %d/3)", attempt))
			} else {
				e.logf(fmt.Sprintf("SteamCMD: retrying (attempt %d/3): %v", attempt, lastErr))
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
		success := false
		var steamErr string
		code, err := runLogged(ctx, steamcmdDir(cache), nil, e.logf, func(line string) {
			if m := steamProgressRe.FindStringSubmatch(line); m != nil && prog != nil {
				if f, err := strconv.ParseFloat(m[1], 64); err == nil {
					prog(f / 100 * 0.99)
				}
			}
			if strings.Contains(line, "Success! App '"+app+"'") || strings.Contains(line, "Success! App \""+app+"\"") {
				success = true
			}
			if strings.HasPrefix(strings.TrimSpace(line), "ERROR!") {
				steamErr = strings.TrimSpace(line)
			}
		}, exe, args...)
		if err != nil {
			return err // could not run / cancelled
		}
		if success && steamErr == "" {
			return nil
		}
		switch {
		case steamErr != "":
			lastErr = errors.New(steamErr)
		case code != 0:
			lastErr = fmt.Errorf("steamcmd exited with code %d", code)
		default:
			lastErr = errors.New("steamcmd did not report success")
		}
	}
	return lastErr
}

func (e *runEnv) stepExtract(ctx context.Context, x *ExtractStep) error {
	file, err := e.path(x.File)
	if err != nil {
		return err
	}
	to := x.To
	if to == "" {
		to = "."
	}
	dest, err := e.path(to)
	if err != nil {
		return err
	}
	e.logf(fmt.Sprintf("Extracting %s", filepath.Base(file)))
	if err := extractArchive(ctx, file, dest, e.root, x.Strip, e.logf); err != nil {
		return err
	}
	if x.Delete {
		os.Remove(file)
	}
	return nil
}

func (e *runEnv) stepFile(f *FileStep) error {
	p, err := e.path(f.Path)
	if err != nil {
		return err
	}
	rel, _ := filepath.Rel(e.root, p)
	if _, err := os.Stat(p); err == nil && !f.Overwrite {
		e.logf(fmt.Sprintf("Keeping existing %s", filepath.ToSlash(rel)))
		return nil
	}
	content, err := e.r(f.Content)
	if err != nil {
		return err
	}
	e.logf(fmt.Sprintf("Writing %s", filepath.ToSlash(rel)))
	return writeFile(p, strings.NewReader(content), 0o644)
}

func (e *runEnv) stepSet(s *SetStep) error {
	p, err := e.path(s.Path)
	if err != nil {
		return err
	}
	values := map[string]string{}
	for k, v := range s.Values {
		rk, err := e.r(k)
		if err != nil {
			return err
		}
		rv, err := e.r(v)
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		if strings.ContainsAny(rv, "\r\n") && s.Format != "json" {
			return fmt.Errorf("%s: value must be a single line", k)
		}
		values[rk] = rv
	}
	var current string
	if b, err := os.ReadFile(p); err == nil {
		current = string(b)
	} else if !os.IsNotExist(err) {
		return err
	}
	out, err := applySet(s.Format, current, values)
	if err != nil {
		return err
	}
	rel, _ := filepath.Rel(e.root, p)
	e.logf(fmt.Sprintf("Updating %s (%d settings)", filepath.ToSlash(rel), len(values)))
	return writeFile(p, strings.NewReader(out), 0o644)
}

func (e *runEnv) stepRun(ctx context.Context, r *RunStep) error {
	src := r.Linux
	if runtime.GOOS == "windows" {
		src = r.Windows
	}
	script, err := e.r(src)
	if err != nil {
		return err
	}
	script = strings.TrimSpace(script)
	if script == "" {
		return nil
	}
	e.logf("$ " + script)
	env := []string{"HOSTDECK_SERVER_DIR=" + e.root}
	if j, _ := e.data["java_bin"].(string); j != "" {
		env = append(env, "JAVA_HOME="+filepath.Dir(j), "PATH="+j+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	code, err := runShell(ctx, e.root, env, e.logf, script)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("command exited with code %d", code)
	}
	return nil
}
