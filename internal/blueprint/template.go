package blueprint

import (
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"text/template"
)

// helperNames are the dynamic values the engine resolves (network) before install/update,
// only when a blueprint references them.
var helperNames = []string{
	"paper_url", "paper_sha256", "paper_build",
	"velocity_url", "velocity_sha256", "velocity_version", "velocity_build",
	"vanilla_url", "vanilla_sha1",
	"fabric_url", "fabric_loader", "fabric_installer",
	"forge_installer_url", "forge_version", "forge_full_version",
	"bedrock_url", "bedrock_version",
	"cfx_artifact_url", "cfx_artifact_build",
	"mc_version",
}

// funcMap returns the template functions. hints maps a version string to a known Java
// major version (filled by resolvers). dry=true never touches the network or disk.
func funcMap(hints map[string]string) template.FuncMap {
	return template.FuncMap{
		"javaFor": func(v any) string {
			s := fmt.Sprint(v)
			if j, ok := hints[s]; ok && j != "" {
				return j
			}
			return javaHeuristic(s)
		},
		"default": func(def string, v any) string {
			s := fmt.Sprint(v)
			if v == nil || s == "" {
				return def
			}
			return s
		},
		"quote": func(v any) string { return strconv.Quote(fmt.Sprint(v)) },
		"shq":   func(v any) string { return shellQuote(fmt.Sprint(v)) },
		"add": func(a, b any) (int, error) {
			x, err := toInt(a)
			if err != nil {
				return 0, err
			}
			y, err := toInt(b)
			if err != nil {
				return 0, err
			}
			return x + y, nil
		},
		"lower":     func(v any) string { return strings.ToLower(fmt.Sprint(v)) },
		"upper":     func(v any) string { return strings.ToUpper(fmt.Sprint(v)) },
		"trim":      func(v any) string { return strings.TrimSpace(fmt.Sprint(v)) },
		"replace":   func(old, new string, v any) string { return strings.ReplaceAll(fmt.Sprint(v), old, new) },
		"contains":  func(sub string, v any) bool { return strings.Contains(fmt.Sprint(v), sub) },
		"hasPrefix": func(p string, v any) bool { return strings.HasPrefix(fmt.Sprint(v), p) },
		"env":       os.Getenv,
		"bool": func(v any) bool {
			b, _ := strconv.ParseBool(strings.TrimSpace(fmt.Sprint(v)))
			return b
		},
	}
}

func toInt(v any) (int, error) {
	switch t := v.(type) {
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case float64:
		return int(t), nil
	default:
		return strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
	}
}

// render executes one template string against data. Unknown names are an error.
func render(src string, data map[string]any, hints map[string]string) (string, error) {
	if !strings.Contains(src, "{{") {
		return src, nil
	}
	t, err := template.New("").Option("missingkey=error").Funcs(funcMap(hints)).Parse(src)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		return "", err
	}
	return sb.String(), nil
}

// shellQuote quotes s for the current OS shell (sh -c / cmd /C).
func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var mcVersionRe = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+))?`)

// javaHeuristic guesses the Java major version a Minecraft version needs when no metadata is available.
func javaHeuristic(v string) string {
	m := mcVersionRe.FindStringSubmatch(v)
	if m == nil {
		return "21"
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch := 0
	if m[3] != "" {
		patch, _ = strconv.Atoi(m[3])
	}
	switch {
	case major >= 26: // year-based versions (26.1+)
		return "25"
	case major != 1:
		return "21"
	case minor > 20 || (minor == 20 && patch >= 5):
		return "21"
	case minor >= 18:
		return "17"
	case minor == 17:
		return "16"
	default:
		return "8"
	}
}

// splitArgs splits a user-provided argument string shell-style (quotes group words).
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := rune(0)
	has := false
	for _, r := range s {
		switch {
		case inQuote != 0:
			if r == inQuote {
				inQuote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			inQuote = r
			has = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if has || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
