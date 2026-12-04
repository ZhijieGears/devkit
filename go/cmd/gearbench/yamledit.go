package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

var (
	partLine  = regexp.MustCompile(`^(\s*)- part:\s*(.+?)\s*$`)
	candLine  = regexp.MustCompile(`^(\s*)- (\{.*\})\s*$`)
	readingKV = regexp.MustCompile(`(, |\{)(cases|ns|cpu|alloc|mem): (\[[^\]]*\]|[^,}]+)`)
	afterRead = regexp.MustCompile(`, (gpu|vram|chosen|why|note):`)
)

func scalar(s string) (string, error) {
	var v string
	if err := yaml.Load([]byte(s), &v); err != nil {
		return "", err
	}
	return v, nil
}

func list(vs []int64) string {
	s := make([]string, len(vs))
	for i, v := range vs {
		s[i] = strconv.FormatInt(v, 10)
	}
	return "[" + strings.Join(s, ", ") + "]"
}

// Edited as text: go.yaml.in/yaml v4.0.0 Dump of the parsed document rewrites long keys as `? key` and requotes
// strings, so a round trip would rewrite the whole file.
func setReadings(doc []byte, readings map[[2]string]*Reading) ([]byte, error) {
	lines := strings.Split(string(doc), "\n")
	done := map[[2]string]bool{}
	part, partIndent := "", -1
	for i, line := range lines {
		if m := partLine.FindStringSubmatch(line); m != nil {
			p, err := scalar(m[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: part: %w", i+1, err)
			}
			part, partIndent = p, len(m[1])
			continue
		}
		m := candLine.FindStringSubmatch(line)
		if m == nil || part == "" || len(m[1]) <= partIndent {
			continue
		}
		var c struct {
			Name string `yaml:"name"`
			Own  bool   `yaml:"own"`
		}
		if err := yaml.Load([]byte(m[2]), &c); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		name := c.Name
		if c.Own && name == "" {
			name = own
		}
		k := [2]string{part, name}
		r := readings[k]
		if r == nil {
			continue
		}
		body := readingKV.ReplaceAllStringFunc(m[2], func(s string) string {
			if strings.HasPrefix(s, "{") {
				return "{"
			}
			return ""
		})
		body = strings.Replace(body, "{, ", "{", 1)
		fields := []string{}
		if r.Cases != "" {
			fields = append(fields, "cases: "+r.Cases)
		}
		fields = append(fields, "ns: "+list(r.NS), "cpu: "+list(r.CPU), "alloc: "+list(r.Alloc), "mem: "+list(r.Mem))
		add := strings.Join(fields, ", ")
		if loc := afterRead.FindStringIndex(body); loc != nil {
			body = body[:loc[0]] + ", " + add + body[loc[0]:]
		} else {
			body = strings.TrimSuffix(body, "}") + ", " + add + "}"
		}
		lines[i] = m[1] + "- " + body
		done[k] = true
	}
	var missing []string
	for k := range readings {
		if !done[k] {
			missing = append(missing, k[0]+" / "+k[1])
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("candidates.yaml has no entry for %s: add it (name, project, version, lang, license) first", strings.Join(missing, ", "))
	}
	out := []byte(strings.Join(lines, "\n"))
	var check any
	if err := yaml.Load(out, &check); err != nil {
		return nil, fmt.Errorf("candidates.yaml no longer parses after writing the readings: %w", err)
	}
	return out, nil
}
