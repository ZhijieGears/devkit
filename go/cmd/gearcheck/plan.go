package main

import (
	"bufio"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

type scope struct {
	contract, deps, bench bool
}

func plan(files []string, hasContract bool) scope {
	if files == nil {
		return scope{contract: hasContract, deps: true, bench: true}
	}
	var s scope
	for _, f := range files {
		if f == "candidates.yaml" || strings.HasPrefix(f, "bench/") {
			s.bench = true
		}
		switch base := path.Base(f); {
		case base == "go.mod" || base == "go.sum":
			s.deps = true
		case strings.HasPrefix(f, "contract/") || strings.HasPrefix(f, "gen/"):
			s.contract = true
		}
	}
	s.contract = hasContract && (s.contract || s.deps)
	return s
}

func isBench(module string) bool { return module == "bench" || strings.HasPrefix(module, "bench/") }

type checked struct {
	module, version, license string
}

func parseLicenses(r io.Reader) ([]checked, error) {
	var out []checked
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("licenses.txt line %d: want module, version and SPDX identifier", n)
		}
		out = append(out, checked{f[0], f[1], f[2]})
	}
	return out, sc.Err()
}

func ignored(entries []checked, allowed []string, version func(module string) string) ([]string, error) {
	var out []string
	for _, e := range entries {
		have := version(e.module)
		if have == "" {
			continue
		}
		if have != e.version {
			return nil, fmt.Errorf("%s is %s, but licenses.txt checked %s: check its license again", e.module, have, e.version)
		}
		if !slices.Contains(allowed, e.license) {
			return nil, fmt.Errorf("%s %s: %s is not allowed", e.module, e.version, e.license)
		}
		out = append(out, e.module)
	}
	return out, nil
}
