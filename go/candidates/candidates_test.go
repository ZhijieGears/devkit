package candidates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const good = `lang: go
functions:
  读取:
  - part: 读取
    status: 已发布
    candidates:
    - {own: true, lang: go, cases: 3/3, ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100], chosen: true}
    - {name: pubid, project: https://example.com/pubid, version: 2.0.62, lang: ruby, license: BSD-2-Clause, why: 要另起进程}
`

func read(t *testing.T, body string, functions []string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "candidates.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errs := Read(dir, functions)
	return errs
}

func TestWithoutTheCatalog(t *testing.T) {
	if errs := read(t, good, nil); len(errs) != 0 {
		t.Errorf("a valid file: %v", errs)
	}
	if errs := read(t, strings.Replace(good, "mem: [100]", "mem: [100, 120]", 1), nil); len(errs) != 0 {
		t.Errorf("mem from every round: %v", errs)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"unquoted comma in a flow mapping": {"why: 要另起进程}", "why: 要另起进程, 慢}", "not found"},
		"no why":                           {", why: 要另起进程", "", "not chosen without a why"},
		"one round":                        {"ns: [9, 10]", "ns: [9]", "at least two rounds"},
		"no mem":                           {", mem: [100]", "", "needs mem"},
		"mem from more rounds than ns":     {"mem: [100]", "mem: [100, 100, 100]", "needs mem"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := read(t, strings.Replace(good, tc.from, tc.to, 1), nil)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors %q do not mention %q", errs, tc.want)
			}
		})
	}
}

func TestWhyOnlyOnceReleased(t *testing.T) {
	inProgress := strings.Replace(strings.Replace(good, "status: 已发布", "status: 进行中", 1), ", why: 要另起进程", ", cases: 1/3", 1)
	if errs := read(t, inProgress, nil); len(errs) != 0 {
		t.Errorf("a part still being measured needs no why yet: %v", errs)
	}
}

func TestCasesBeforeReadings(t *testing.T) {
	inProgress := strings.Replace(good, "status: 已发布", "status: 进行中", 1)
	unmeasured := strings.Replace(inProgress, ", ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100], chosen: true", "", 1)
	if errs := read(t, unmeasured, nil); len(errs) != 0 {
		t.Errorf("cases known before measuring: %v", errs)
	}
	released := strings.Replace(good, ", ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100]", "", 1)
	if errs := strings.Join(read(t, released, nil), "\n"); !strings.Contains(errs, "chosen without readings") {
		t.Errorf("a released part's chosen candidate without readings: %q", errs)
	}
	noCases := strings.Replace(good, "cases: 3/3, ", "", 1)
	if errs := strings.Join(read(t, noCases, nil), "\n"); !strings.Contains(errs, "readings without cases") {
		t.Errorf("readings without cases: %q", errs)
	}
}

func TestCandidatesNotRun(t *testing.T) {
	inProgress := strings.Replace(good, "status: 已发布", "status: 进行中", 1)
	zxing := "{name: zxing, project: https://github.com/zxing/zxing, lang: java, why: 从 Go 调要另起 JVM 进程}"
	ok := strings.Replace(inProgress, "    - {name: pubid", "    - "+zxing+"\n    - {name: pubid", 1)
	if errs := read(t, ok, nil); len(errs) != 0 {
		t.Errorf("a candidate ruled out without running it: %v", errs)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"no why":          {", why: 从 Go 调要另起 JVM 进程}", "}", "needs the why"},
		"chosen":          {"lang: java,", "lang: java, chosen: true,", "cannot be chosen"},
		"no project":      {"project: https://github.com/zxing/zxing, ", "", "needs name and project"},
		"run, no version": {"lang: java,", "lang: java, cases: 1/3,", "needs name, project, version and license"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := read(t, strings.Replace(ok, tc.from, tc.to, 1), nil)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors %q do not mention %q", errs, tc.want)
			}
		})
	}
}

func TestWithTheCatalog(t *testing.T) {
	errs := strings.Join(read(t, good, []string{"读取", "写入"}), "\n")
	if !strings.Contains(errs, `catalog function "写入" missing`) {
		t.Errorf("errors %q", errs)
	}
}

func TestSameCaseReadings(t *testing.T) {
	inProgress := strings.Replace(good, "status: 已发布", "status: 进行中", 1)
	withLib := strings.Replace(inProgress, "{name: pubid,", "{name: lib, project: https://x, version: v1, lang: go, license: MIT, cases: 2/3, ns: [5, 6], cpu: [5, 6], alloc: [1, 1], mem: [9], SAME}\n    - {name: pubid,", 1)
	ok := strings.Replace(withLib, "SAME", "same: {ns: [4, 4], cpu: [4, 4], alloc: [1, 1], own: {ns: [3, 3], cpu: [3, 3], alloc: [0, 0]}}", 1)
	if errs := read(t, ok, nil); len(errs) != 0 {
		t.Errorf("valid same-case readings: %v", errs)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"one round of the own":     {"own: {ns: [3, 3]", "own: {ns: [3]", "same two or more rounds"},
		"a candidate passing all":  {"cases: 2/3", "cases: 3/3", "does not pass some and fail some"},
		"a candidate passing none": {"cases: 2/3", "cases: 0/3", "does not pass some and fail some"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := read(t, strings.Replace(ok, tc.from, tc.to, 1), nil)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors %q do not mention %q", errs, tc.want)
			}
		})
	}
}

func TestLoadReadings(t *testing.T) {
	ok := strings.Replace(good, "functions:", "load:\n  all: {ns: [10, 11], mem: [100, 100]}\n  units:\n    - {unit: a, ns: [1, 2], cpu: [1, 2], mem: [5, 5]}\n    - {unit: country-ES, ns: [1, 2], cpu: [1, 2], mem: [5, 5]}\nfunctions:", 1)
	if errs := read(t, ok, nil); len(errs) != 0 {
		t.Errorf("valid load readings: %v", errs)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"all from one round":   {"all: {ns: [10, 11]", "all: {ns: [10]", "all needs ns and mem"},
		"a unit twice":         {"unit: country-ES", "unit: a", `unit "a" twice`},
		"a unit, other rounds": {"{unit: a, ns: [1, 2], cpu: [1, 2], mem: [5, 5]}", "{unit: a, ns: [1, 2, 3], cpu: [1, 2, 3], mem: [5, 5, 5]}", `unit "a" needs`},
	} {
		t.Run(name, func(t *testing.T) {
			errs := read(t, strings.Replace(ok, tc.from, tc.to, 1), nil)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors %q do not mention %q", errs, tc.want)
			}
		})
	}
}
