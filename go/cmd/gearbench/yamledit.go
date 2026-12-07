package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/ZhijieGears/devkit/go/candidates"
	"github.com/ZhijieGears/devkit/go/internal/benchlist"
)

var (
	partLine  = regexp.MustCompile(`^(\s*)- part:\s*(.+?)\s*$`)
	candLine  = regexp.MustCompile(`^(\s*)- (\{.*\})\s*$`)
	readingKV = regexp.MustCompile(`(, |\{)(cases|ns|cpu|alloc|mem): (\[[^\]]*\]|[^,}]+)`)
	casesKV   = regexp.MustCompile(`(, |\{)cases: [^,}]+`)
	afterRead = regexp.MustCompile(`, (gpu|vram|chosen|why|note):`)
	plainUnit = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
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
		var c candidates.Candidate
		if err := yaml.Load([]byte(m[2]), &c); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		k := [2]string{part, c.ListedName()}
		r := readings[k]
		if r == nil {
			continue
		}
		done[k] = true
		// An untimed candidate (failed fit) only runs the correctness test: its row gets the cases, and readings
		// from an earlier timed run stay as they are.
		replaced, fields := readingKV, []string{}
		if r.NS == nil {
			if r.Cases == "" {
				continue
			}
			replaced = casesKV
		} else {
			fields = append(fields, "ns: "+list(r.NS), "cpu: "+list(r.CPU), "alloc: "+list(r.Alloc), "mem: "+list(r.Mem))
		}
		if r.Cases != "" {
			fields = append([]string{"cases: " + r.Cases}, fields...)
		}
		add := strings.Join(fields, ", ")
		body := m[2]
		if loc := replaced.FindStringIndex(body); loc != nil {
			// The new fields take the place of the first old one; the other old ones are removed.
			lead := body[loc[0] : loc[0]+1]
			if lead == "," {
				lead = ", "
			}
			body = body[:loc[0]] + lead + add + replaced.ReplaceAllStringFunc(body[loc[1]:], func(string) string { return "" })
		} else if loc := afterRead.FindStringIndex(body); loc != nil {
			body = body[:loc[0]] + ", " + add + body[loc[0]:]
		} else {
			body = strings.TrimSuffix(body, "}") + ", " + add + "}"
		}
		lines[i] = m[1] + "- " + body
	}
	var missing []string
	for k := range readings {
		if !done[k] {
			missing = append(missing, k[0]+" / "+k[1])
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, fmt.Errorf("candidates.yaml has no entry for %s that gearbench can write to: under its part each candidate's row must be a one-line flow mapping (- {name: …, project: …, version: …, lang: …, license: …}); add or rewrite it first", strings.Join(missing, ", "))
	}
	out := []byte(strings.Join(lines, "\n"))
	var check any
	if err := yaml.Load(out, &check); err != nil {
		return nil, fmt.Errorf("candidates.yaml no longer parses after writing the readings: %w", err)
	}
	return out, nil
}

func writable(doc []byte, cands []Candidate, natives []benchlist.Native) error {
	dry := map[[2]string]*Reading{}
	timed := func() *Reading {
		return &Reading{Cases: "0/0", NS: []int64{0}, CPU: []int64{0}, Alloc: []int64{0}, Mem: []int64{0}}
	}
	for _, c := range cands {
		dry[[2]string{c.Part, c.Name}] = timed()
		if c.Footprint == "" {
			dry[[2]string{c.Part, c.Name}] = &Reading{Cases: "0/0"}
		}
	}
	for _, n := range natives {
		dry[[2]string{n.Part, n.Candidate}] = timed()
	}
	if len(dry) == 0 {
		return nil
	}
	_, err := setReadings(doc, dry)
	return err
}

func setLoad(doc []byte, l *candidates.Load) ([]byte, error) {
	block := []string{"load:", fmt.Sprintf("  all: {ns: %s, mem: %s}", list(l.All.NS), list(l.All.Mem))}
	if len(l.Units) > 0 {
		block = append(block, "  units:")
		for _, u := range l.Units {
			name := u.Unit
			if !plainUnit.MatchString(name) {
				name = strconv.Quote(name)
			}
			block = append(block, fmt.Sprintf("    - {unit: %s, ns: %s, cpu: %s, mem: %s}", name, list(u.NS), list(u.CPU), list(u.Mem)))
		}
	}
	lines := strings.Split(string(doc), "\n")
	start, end := -1, -1
	for i, line := range lines {
		switch {
		case start < 0 && line == "load:":
			start = i
		case start >= 0 && end < 0 && line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "#"):
			end = i
		}
	}
	if start < 0 {
		start = slices.Index(lines, "functions:")
		if start < 0 {
			return nil, errors.New("candidates.yaml has no top-level functions key")
		}
		end = start
	} else if end < 0 {
		end = len(lines)
	}
	out := []byte(strings.Join(slices.Concat(lines[:start], block, lines[end:]), "\n"))
	var check any
	if err := yaml.Load(out, &check); err != nil {
		return nil, fmt.Errorf("candidates.yaml no longer parses after writing the load readings: %w", err)
	}
	return out, nil
}
