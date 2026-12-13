package blueprint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// applySet merges values into content (the current file, possibly empty) in the given format.
// Existing keys are updated in place (comments and order kept); missing keys are appended.
func applySet(format, content string, values map[string]string) (string, error) {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	switch format {
	case "properties":
		return setProperties(content, keys, values), nil
	case "cfg":
		return setCfg(content, keys, values), nil
	case "ini":
		return setINI(content, keys, values), nil
	case "toml":
		return setTOML(content, keys, values), nil
	case "json":
		return setJSON(content, keys, values)
	case "xml-property":
		return setXMLProperty(content, keys, values), nil
	}
	return "", fmt.Errorf("unknown set format %q", format)
}

func splitLines(content string) (lines []string, eol string) {
	eol = "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimSuffix(content, "\n")
	if content == "" {
		return nil, eol
	}
	return strings.Split(content, "\n"), eol
}

func joinLines(lines []string, eol string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, eol) + eol
}

// ---- properties: key=value (Java .properties, Minecraft server.properties, Bedrock) ----

func setProperties(content string, keys []string, values map[string]string) string {
	lines, eol := splitLines(content)
	done := map[string]bool{}
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || t[0] == '#' || t[0] == '!' {
			continue
		}
		idx := strings.IndexAny(t, "=:")
		if idx < 0 {
			continue
		}
		k := strings.TrimSpace(t[:idx])
		if v, ok := values[k]; ok && !done[k] {
			lines[i] = k + "=" + escapeProperty(v)
			done[k] = true
		}
	}
	for _, k := range keys {
		if !done[k] {
			lines = append(lines, k+"="+escapeProperty(values[k]))
		}
	}
	return joinLines(lines, eol)
}

// escapeProperty keeps values on one line. Backslashes are written as-is: most game servers
// (Bedrock, Terraria, Minecraft) read these files literally, not with Java escaping.
func escapeProperty(v string) string {
	return strings.NewReplacer("\r", "", "\n", " ").Replace(v)
}

// ---- cfg: Cfx.re server.cfg (set key "value" / sets / setr / bare commands) ----
//
// A key matches a line whose first word is the key itself (e.g. `sv_licenseKey x`,
// `endpoint_add_tcp "..."`) or `set|sets|setr <key> ...`. The matched line keeps its verb.
// Missing keys are appended as `set key "value"`; prefix a key with "!" to append it as a bare
// command instead (`endpoint_add_tcp "0.0.0.0:30120"`).

func setCfg(content string, keys []string, values map[string]string) string {
	lines, eol := splitLines(content)
	type spec struct{ name, value string }
	specs := map[string]spec{} // lower-case name -> spec
	for _, k := range keys {
		specs[strings.ToLower(strings.TrimPrefix(k, "!"))] = spec{strings.TrimPrefix(k, "!"), values[k]}
	}
	done := map[string]bool{}
	for i, l := range lines {
		f := cfgFields(l)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") || strings.HasPrefix(f[0], "//") {
			continue
		}
		verb := strings.ToLower(f[0])
		indent := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if (verb == "set" || verb == "sets" || verb == "setr") && len(f) >= 2 {
			name := strings.ToLower(f[1])
			if s, ok := specs[name]; ok {
				lines[i] = indent + f[0] + " " + f[1] + " " + cfgQuote(s.value)
				done[name] = true
			}
			continue
		}
		if s, ok := specs[verb]; ok {
			lines[i] = indent + f[0] + " " + cfgQuote(s.value)
			done[verb] = true
		}
	}
	for _, k := range keys {
		name := strings.ToLower(strings.TrimPrefix(k, "!"))
		if done[name] {
			continue
		}
		s := specs[name]
		if strings.HasPrefix(k, "!") {
			lines = append(lines, s.name+" "+cfgQuote(s.value))
		} else {
			lines = append(lines, "set "+s.name+" "+cfgQuote(s.value))
		}
		done[name] = true
	}
	return joinLines(lines, eol)
}

func cfgQuote(v string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), `"`, `\"`) + `"`
}

func cfgFields(l string) []string {
	return strings.Fields(strings.TrimSpace(l))
}

// ---- ini: [Section] key=value. Keys are "Section.Key" (split at the last dot) or "Key" for
// the top (before any section). Unreal-style section names with dots/slashes work.

func setINI(content string, keys []string, values map[string]string) string {
	lines, eol := splitLines(content)
	type kv struct{ section, key, value string }
	var wants []kv
	for _, k := range keys {
		sec, key := "", k
		if i := strings.LastIndex(k, "."); i >= 0 {
			sec, key = k[:i], k[i+1:]
		}
		wants = append(wants, kv{sec, key, values[k]})
	}
	done := make([]bool, len(wants))
	section := ""
	lastLineOf := map[string]int{"": -1} // index of the last line belonging to each section
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section = t[1 : len(t)-1]
			lastLineOf[section] = i
			continue
		}
		if t != "" {
			lastLineOf[section] = i
		}
		if t == "" || t[0] == ';' || t[0] == '#' {
			continue
		}
		idx := strings.Index(t, "=")
		if idx < 0 {
			continue
		}
		k := strings.TrimSpace(t[:idx])
		for j, w := range wants {
			if !done[j] && strings.EqualFold(w.section, section) && strings.EqualFold(w.key, k) {
				lines[i] = k + "=" + w.value
				done[j] = true
			}
		}
	}
	// Insert missing keys at the end of their section (or create the section).
	for j, w := range wants {
		if done[j] {
			continue
		}
		at, ok := -2, false
		for sec, idx := range lastLineOf {
			if strings.EqualFold(sec, w.section) {
				at, ok = idx, true
				break
			}
		}
		line := w.key + "=" + w.value
		if !ok {
			if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
				lines = append(lines, "")
			}
			lines = append(lines, "["+w.section+"]", line)
			lastLineOf[w.section] = len(lines) - 1
			continue
		}
		pos := at + 1
		lines = append(lines[:pos], append([]string{line}, lines[pos:]...)...)
		for sec, idx := range lastLineOf {
			if idx >= pos {
				lastLineOf[sec] = idx + 1
			}
		}
		lastLineOf[w.section] = pos
	}
	return joinLines(lines, eol)
}

// ---- toml: top-level `key = value` or "table.key" inside [table] (simple, line based) ----

var tomlBare = regexp.MustCompile(`^-?\d+(\.\d+)?$|^(true|false)$`)

func tomlValue(v string) string {
	if tomlBare.MatchString(v) {
		return v
	}
	return strconv.Quote(v)
}

func setTOML(content string, keys []string, values map[string]string) string {
	ini := map[string]string{}
	var ikeys []string
	for _, k := range keys {
		ini[k] = tomlValue(values[k])
		ikeys = append(ikeys, k)
	}
	out := setINI(content, ikeys, ini)
	// setINI writes key=value; TOML style is key = value — normalize only lines we produced.
	lines, eol := splitLines(out)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || t[0] == '#' || t[0] == '[' {
			continue
		}
		if idx := strings.Index(l, "="); idx > 0 && !strings.Contains(l[:idx], " ") {
			k := l[:idx]
			for _, want := range ikeys {
				short := want
				if j := strings.LastIndex(want, "."); j >= 0 {
					short = want[j+1:]
				}
				if strings.EqualFold(short, k) {
					lines[i] = k + " = " + l[idx+1:]
					break
				}
			}
		}
	}
	return joinLines(lines, eol)
}

// ---- json: keys may be dotted paths into nested objects; values that are JSON literals
// (numbers, true/false, null) are written as such, everything else as strings.

func setJSON(content string, keys []string, values map[string]string) (string, error) {
	root := map[string]any{}
	if strings.TrimSpace(content) != "" {
		dec := json.NewDecoder(strings.NewReader(content))
		dec.UseNumber()
		if err := dec.Decode(&root); err != nil {
			return "", fmt.Errorf("existing JSON: %w", err)
		}
	}
	for _, k := range keys {
		parts := strings.Split(k, ".")
		m := root
		for _, p := range parts[:len(parts)-1] {
			next, ok := m[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				m[p] = next
			}
			m = next
		}
		m[parts[len(parts)-1]] = jsonLiteral(values[k])
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func jsonLiteral(v string) any {
	t := strings.TrimSpace(v)
	switch t {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if regexp.MustCompile(`^-?(0|[1-9]\d*)(\.\d+)?$`).MatchString(t) {
		return json.Number(t)
	}
	return v
}

// ---- xml-property: <property name="Key" value="..."/> (7 Days to Die serverconfig.xml) ----

func setXMLProperty(content string, keys []string, values map[string]string) string {
	done := map[string]bool{}
	for _, k := range keys {
		re := regexp.MustCompile(`(<property\s+name="` + regexp.QuoteMeta(k) + `"\s+value=")[^"]*(")`)
		if re.MatchString(content) {
			v := xmlEscape(values[k])
			content = re.ReplaceAllStringFunc(content, func(m string) string {
				sub := re.FindStringSubmatch(m)
				return sub[1] + v + sub[2]
			})
			done[k] = true
		}
	}
	var missing []string
	for _, k := range keys {
		if !done[k] {
			missing = append(missing, `	<property name="`+xmlEscape(k)+`" value="`+xmlEscape(values[k])+`"/>`)
		}
	}
	if len(missing) == 0 {
		return content
	}
	if i := strings.LastIndex(content, "</ServerSettings>"); i >= 0 {
		return content[:i] + strings.Join(missing, "\n") + "\n" + content[i:]
	}
	if strings.TrimSpace(content) == "" {
		return "<?xml version=\"1.0\"?>\n<ServerSettings>\n" + strings.Join(missing, "\n") + "\n</ServerSettings>\n"
	}
	return content + strings.Join(missing, "\n") + "\n"
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
