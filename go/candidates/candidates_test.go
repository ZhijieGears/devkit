package candidates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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
	inProgress := strings.Replace(strings.Replace(good, "status: 已发布", "status: 进行中", 1), ", why: 要另起进程", "", 1)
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
	oneRound := strings.NewReplacer("[10, 11]", "[10]", "[100, 100]", "[100]", "[1, 2]", "[1]", "[5, 5]", "[5]").Replace(ok)
	if errs := read(t, oneRound, nil); len(errs) != 0 {
		t.Errorf("load readings from one round: %v", errs)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"all without mem":      {"mem: [100, 100]}", "mem: []}", "all needs ns and mem"},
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

func TestNotMeasuredNeedsOnlyNameAndProject(t *testing.T) {
	inProgress := strings.Replace(good, "status: 已发布", "status: 进行中", 1)
	ok := strings.Replace(inProgress, "    - {name: pubid", "    - {name: zxing, project: https://github.com/zxing/zxing, lang: java}\n    - {name: pubid", 1)
	if errs := read(t, ok, nil); len(errs) != 0 {
		t.Errorf("a candidate listed before it is measured: %v", errs)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"no project":           {"project: https://github.com/zxing/zxing, ", "", "needs name and project"},
		"measured, no version": {"lang: java}", "lang: java, cases: 1/3}", "needs name, project, version and license"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := read(t, strings.Replace(ok, tc.from, tc.to, 1), nil)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors %q do not mention %q", errs, tc.want)
			}
		})
	}
	released := strings.NewReplacer(", chosen: true}", "}", "status: 进行中", "status: 已发布", "lang: java}", "lang: java, chosen: true}").Replace(ok)
	if errs := strings.Join(read(t, released, nil), "\n"); !strings.Contains(errs, "chosen without readings") {
		t.Errorf("a candidate not measured cannot be chosen once released: %q", errs)
	}
}

// complete is a released part with every item section 2.3 asks for.
const complete = `lang: go
functions:
  读取:
  - part: 读取
    status: 已发布
    search:
      standard: none
      complete: [zint]
      used: [zint, pubid]
      best: {go: none, rust: none, c_cpp: [zint], python: none, java: none, javascript: none}
      new: none
      sources: [pkg.go.dev, crates.io, PyPI, Maven Central, npm, GitHub, kb知识库]
    rewrite: {condition: flawed, why: 唯一的完整实现要 cgo}
    data_sources: [{for: ES, title: BOE, url: "https://www.boe.es/"}]
    candidates:
    - {own: true, lang: go, cases: 3/3, ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100], chosen: true}
    - {name: zint, project: https://example.com/zint, version: 2.16.0, lang: c, license: BSD-3-Clause, roles: [measured, reference], fit: {extras: 多 40 种码制, released: 2025-08-01, commits: 120, license_use: project, deploy: 经 cgo，要 C 工具链, vulns: none}, cases: 3/3, ns: [30, 31], cpu: [30, 31], alloc: [1, 1], mem: [9], out: slower, why: 慢约 3 倍}
    - {name: zint, form: wasm, cases: 3/3, ns: [60, 61], cpu: [60, 61], alloc: [1, 1], mem: [90], out: slower, why: 慢约 6 倍}
    - {name: pubid, project: https://example.com/pubid, version: 2.0.62, lang: ruby, license: BSD-2-Clause, roles: [blueprint], fit: {extras: none, released: none, commits: 0, license_use: blueprint, deploy: 要 Ruby 运行时, vulns: none}, why: 要另起 Ruby 进程，部署成本不相称}
    delivery: {candidate: zint, form: wasm, why: 嵌进 Go 先用 WASM}
`

func incomplete(t *testing.T, body string) ([]string, []string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "candidates.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, errs := Read(dir, nil)
	if f == nil {
		t.Fatalf("does not parse: %v", errs)
	}
	return errs, f.Incomplete()
}

func TestNoReferenceWithWhy(t *testing.T) {
	body := strings.Replace(complete, "roles: [measured, reference]", "roles: [measured]", 1)
	body = strings.Replace(body, "    rewrite: {condition: flawed", "    no_reference: 会拆分的实现都要 .NET 或 JVM\n    rewrite: {condition: flawed", 1)
	if errs, inc := incomplete(t, body); len(errs) != 0 || len(inc) != 0 {
		t.Errorf("errors %q, incomplete %q", errs, inc)
	}
}

func TestCommitsNoneForClosedSource(t *testing.T) {
	body := strings.Replace(complete, "released: none, commits: 0,", "released: none, commits: none,", 1)
	if errs, inc := incomplete(t, body); len(errs) != 0 || len(inc) != 0 {
		t.Fatalf("commits: none: errors %q, incomplete %q", errs, inc)
	}
	f := mustRead(t, body)
	b, err := json.Marshal(f.Functions["读取"][0].Candidates)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"commits":"none"`, `"commits":120`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("JSON %s lacks %s", b, want)
		}
	}
	for _, bad := range []string{"commits: some,", "commits: -1,", "commits: 1.5,"} {
		errs := read(t, strings.Replace(complete, "commits: 0,", bad, 1), nil)
		if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, "commits") }) {
			t.Errorf("%q accepted: %q", bad, errs)
		}
	}
}

func TestCompleteRecord(t *testing.T) {
	errs, inc := incomplete(t, complete)
	if len(errs) != 0 || len(inc) != 0 {
		t.Fatalf("a complete record: format %v, incomplete %v", errs, inc)
	}
	b, err := json.Marshal(mustRead(t, complete).Functions["读取"][0].Search)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"standard":[],"complete":["zint"]`; !strings.Contains(string(b), want) {
		t.Errorf("JSON %s lacks %s: none is an empty list", b, want)
	}
}

func mustRead(t *testing.T, body string) *File {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "candidates.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, _ := Read(dir, nil)
	return f
}

func TestRecordForm(t *testing.T) {
	for name, tc := range map[string]struct{ from, to, want string }{
		"class names no candidate":       {"complete: [zint]", "complete: [zxing]", `names "zxing", which is not a candidate`},
		"class neither list nor none":    {"standard: none", "standard: 无", "a list of candidate names, or none"},
		"delivered form unknown":         {"form: wasm, cases", "form: jni, cases", `form "jni" is not one of`},
		"delivered without its entry":    {"{name: zint, form: wasm", "{name: zxing, form: wasm", `needs the candidate "zxing" itself`},
		"delivered entry with a project": {"{name: zint, form: wasm,", "{name: zint, form: wasm, project: https://x,", "only the readings of a delivered form"},
		"listed twice":                   {"{name: pubid,", "{name: zint,", `"zint" listed twice`},
		"role unknown":                   {"roles: [blueprint]", "roles: [baseline]", `role "baseline"`},
		"fit without commits":            {"commits: 120, ", "", "fit needs extras"},
		"fit date":                       {"released: 2025-08-01", "released: 2025-08", "not YYYY-MM-DD or none"},
		"fit licence use":                {"license_use: project", "license_use: yes", `license_use="yes"`},
		"delivery of no candidate":       {"delivery: {candidate: zint", "delivery: {candidate: zxing", `delivery names "zxing"`},
		"delivery without why":           {", why: 嵌进 Go 先用 WASM}", "}", "delivery needs a form"},
		"rewrite condition":              {"condition: flawed", "condition: 3", "rewrite needs a condition"},
		"strong without numbers":         {"    rewrite:", "    strong: 已经够快\n    rewrite:", "strong needs the numbers"},
		"data source without for":        {"{for: ES, ", "{", "data source"},
	} {
		t.Run(name, func(t *testing.T) {
			errs := read(t, strings.Replace(complete, tc.from, tc.to, 1), nil)
			if !strings.Contains(strings.Join(errs, "\n"), tc.want) {
				t.Errorf("errors %q do not mention %q", errs, tc.want)
			}
		})
	}
}

func TestIncompleteRecord(t *testing.T) {
	for name, tc := range map[string]struct{ from, to, want string }{
		"a class left out":                {"      new: none\n", "", "search lacks new"},
		"a language left out":             {"java: none, ", "", "search lacks best.java"},
		"no sources":                      {"      sources: [pkg.go.dev, crates.io, PyPI, Maven Central, npm, GitHub, kb知识库]\n", "", "search lacks the sources"},
		"no fit":                          {"fit: {extras: none, released: none, commits: 0, license_use: blueprint, deploy: 要 Ruby 运行时, vulns: none}, ", "", `"pubid" lacks fit`},
		"no roles and no reason":          {"roles: [blueprint], fit: {extras: none, released: none, commits: 0, license_use: blueprint, deploy: 要 Ruby 运行时, vulns: none}, why: 要另起 Ruby 进程，部署成本不相称}", "fit: {extras: none, released: none, commits: 0, license_use: blueprint, deploy: 要 Ruby 运行时, vulns: none}}", `"pubid" plays no role and gives no reason`},
		"no version":                      {"version: 2.0.62, ", "", `"pubid" lacks version or license`},
		"measured without the role":       {"roles: [measured, reference]", "roles: [reference]", `"zint" has readings but not the role measured`},
		"the role without readings":       {"roles: [blueprint]", "roles: [measured, blueprint]", `"pubid" has the role measured but no readings`},
		"no reference":                    {"roles: [measured, reference]", "roles: [measured]", "no candidate has the role reference"},
		"no_reference beside a reference": {"    rewrite: {condition: flawed", "    no_reference: 没有能跑的实现\n    rewrite: {condition: flawed", "no_reference is given but"},
		"no rewrite":                      {"    rewrite: {condition: flawed, why: 唯一的完整实现要 cgo}\n", "", "rewrite: the condition"},
		"own chosen, no condition":        {"condition: flawed", "condition: none", "gives no condition"},
		"delivered, no delivery":          {"    delivery: {candidate: zint, form: wasm, why: 嵌进 Go 先用 WASM}\n", "", "delivery does not say"},
		"delivery form unmeasured":        {"delivery: {candidate: zint, form: wasm", "delivery: {candidate: zint, form: cgo", "no readings in that form"},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(complete, tc.from, tc.to, 1)
			if body == complete {
				t.Fatalf("%q not in the record", tc.from)
			}
			_, inc := incomplete(t, body)
			if !strings.Contains(strings.Join(inc, "\n"), tc.want) {
				t.Errorf("incomplete %q does not mention %q", inc, tc.want)
			}
		})
	}
}

func TestChosenInAnotherLanguage(t *testing.T) {
	body := strings.NewReplacer(", chosen: true}", "}", "out: slower, why: 慢约 6 倍}", "chosen: true}").Replace(complete)
	body = strings.Replace(body, "{own: true, lang: go, cases: 3/3, ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100]}", "{own: true, lang: go, cases: 3/3, ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100], out: slower, why: 慢}", 1)
	if errs, inc := incomplete(t, body); len(errs) != 0 || len(inc) != 0 {
		t.Fatalf("the delivered form of a C library chosen: format %v, incomplete %v", errs, inc)
	}
	native := strings.NewReplacer("chosen: true}", "out: slower, why: 慢约 6 倍}", "out: slower, why: 慢约 3 倍}", "chosen: true}").Replace(body)
	if _, inc := incomplete(t, native); !strings.Contains(strings.Join(inc, "\n"), "chosen in its own language c") {
		t.Errorf("the native entry of a C library chosen in a Go Gear: %q", inc)
	}
}

// A clearly-behind candidate that was neither measured nor used as a reference or blueprint is listed with its
// reason only (launchpad docs/platform/gears.md section 2.3): roles say what a candidate did.
func TestListedWithReasonNeedsNoRole(t *testing.T) {
	body := strings.Replace(complete, "roles: [blueprint], ", "", 1)
	if _, inc := incomplete(t, body); len(inc) != 0 {
		t.Errorf("an unmeasured candidate with its reason and no role: %v", inc)
	}
}

// Parts compared by recognition rate (blurred or tilted inputs no implementation reads in full) are strong enough
// when the chosen implementation reads the most of the measured candidates, within 2% of the cases (launchpad
// docs/platform/gears.md section 2.3).
func TestStrongByRecognitionRate(t *testing.T) {
	strong := strings.Replace(complete, "    search:\n", "    rate: true\n    strong: 读对的最多，每张图 10 ms、常驻 8 MB\n    search:\n", 1)
	f := mustRead(t, strong)
	p := &f.Functions["读取"][0]
	p.Search = nil
	for i := range p.Candidates {
		if p.Candidates[i].Cases != "" {
			p.Candidates[i].Cases = "60/100"
		}
	}
	chosen := -1
	for i, c := range p.Candidates {
		if c.Chosen {
			chosen = i
		}
	}
	p.Candidates[chosen].Cases = "80/100"
	if inc := f.Incomplete(); len(inc) != 0 {
		t.Errorf("a rate part whose choice reads the most: %v", inc)
	}
	for i := range p.Candidates {
		if i != chosen && p.Candidates[i].Cases != "" {
			p.Candidates[i].Cases = "83/100"
			break
		}
	}
	if inc := strings.Join(f.Incomplete(), "\n"); !strings.Contains(inc, "reads fewer") {
		t.Errorf("a rate part whose choice reads 3%% fewer than another: %q", inc)
	}
}

func TestNoSearch(t *testing.T) {
	f := mustRead(t, complete)
	f.Functions["读取"][0].Search = nil
	if inc := strings.Join(f.Incomplete(), "\n"); !strings.Contains(inc, "search: the five classes") {
		t.Errorf("no search: %q", inc)
	}
}

func TestStrongEnoughNeedsNoSearch(t *testing.T) {
	f := mustRead(t, strings.Replace(complete, "    search:\n", "    strong: 用例 3/3 全过，每个值 10 ns、常驻 100 B，换实现对项目没有差别\n    search:\n", 1))
	f.Functions["读取"][0].Search = nil
	if inc := f.Incomplete(); len(inc) != 0 {
		t.Errorf("a strong-enough part without the search: %v", inc)
	}
	f.Functions["读取"][0].Candidates[0].Cases = "2/3"
	if inc := strings.Join(f.Incomplete(), "\n"); !strings.Contains(inc, "pass every case") {
		t.Errorf("strong with a case failing: %q", inc)
	}
}

// A table the project provides (launchpad docs/platform/gears.md section 3.3) has no implementation to compare: the
// code reading it is the part that reads the data packages. Released, it needs only the note saying so; it records no
// candidates, search, strong, delivery or rewrite.
func TestProvidedTable(t *testing.T) {
	const provided = `lang: go
functions:
  码表:
  - part: 国家与地区（ISO 3166-1）
    status: 已发布
    provided: 由项目提供，从项目的 CSV 构建；读它的代码是“数据包按代码与日期查”
`
	errs, inc := incomplete(t, provided)
	if len(errs) != 0 || len(inc) != 0 {
		t.Errorf("a released provided table: %v %v", errs, inc)
	}
	withCandidate := provided + "    candidates:\n    - {own: true, lang: go, cases: 3/3, ns: [9, 10], cpu: [9, 10], alloc: [0, 0], mem: [100], chosen: true}\n"
	if errs := read(t, withCandidate, nil); !strings.Contains(strings.Join(errs, "\n"), "provided") {
		t.Errorf("a provided table listing candidates: %q", errs)
	}
	withRewrite := provided + "    rewrite: {condition: none, why: 项目提供}\n"
	if errs := read(t, withRewrite, nil); !strings.Contains(strings.Join(errs, "\n"), "provided") {
		t.Errorf("a provided table with a rewrite: %q", errs)
	}
}

const fitDecided = `lang: go
functions:
  读取:
  - part: 读取
    status: 已发布
    search:
      standard: none
      complete: [lib]
      used: [lib]
      best: {go: [lib], rust: none, c_cpp: none, python: none, java: none, javascript: none}
      new: none
      sources: [pkg.go.dev, crates.io, PyPI, Maven Central, npm, GitHub, kb知识库]
    rewrite: {condition: flawed, why: lib 漏掉闰年}
    candidates:
    - {own: true, lang: go, cases: 3/3, chosen: true, note: 适配已定，不测}
    - {name: lib, project: https://example.com/lib, version: 1.0.0, lang: go, license: MIT, roles: [reference], fit: {extras: none, released: 2025-01-01, commits: 3, license_use: project, deploy: 进程内, vulns: none}, cases: 2/3, why: 漏掉闰年}
`

// Timing only chooses among implementations that all fit (launchpad docs/platform/gears.md section 2.3): with
// fewer than two candidates passing fit (every case, no hard flaw; the own implementation counts), a released part's
// chosen row may stay unmeasured when its note or why says so.
func TestFitDecidedPartIsNotMeasured(t *testing.T) {
	if errs, inc := incomplete(t, fitDecided); len(errs) != 0 || len(inc) != 0 {
		t.Fatalf("one candidate passing fit: errors %q, incomplete %q", errs, inc)
	}
	withWhy := strings.Replace(fitDecided, "note: 适配已定，不测", "why: 适配已定，不测", 1)
	if errs, inc := incomplete(t, withWhy); len(errs) != 0 || len(inc) != 0 {
		t.Errorf("the reason as why: errors %q, incomplete %q", errs, inc)
	}
	selected := strings.Replace(fitDecided, "status: 已发布", "status: 已选定", 1)
	if errs, inc := incomplete(t, selected); len(errs) != 0 || len(inc) != 0 {
		t.Errorf("a part merged into main: errors %q, incomplete %q", errs, inc)
	}
	measuredLoser := strings.Replace(fitDecided, "cases: 2/3, why", "cases: 2/3, ns: [30, 31], cpu: [30, 31], alloc: [1, 1], mem: [9], why", 1)
	measuredLoser = strings.Replace(measuredLoser, "roles: [reference]", "roles: [measured, reference]", 1)
	if errs, inc := incomplete(t, measuredLoser); len(errs) != 0 || len(inc) != 0 {
		t.Errorf("readings of a candidate that does not pass fit: errors %q, incomplete %q", errs, inc)
	}
	flawed := strings.Replace(fitDecided, "cases: 2/3, why: 漏掉闰年", "cases: 3/3, out: maintenance, why: 2019 年起没有提交", 1)
	for name, body := range map[string]string{
		"maintenance":  flawed,
		"deploy":       strings.Replace(flawed, "out: maintenance", "out: deploy", 1),
		"licence":      strings.Replace(fitDecided, "cases: 2/3, why: 漏掉闰年", "cases: 3/3, out: license, why: GPL", 1),
		"licence use":  strings.Replace(strings.Replace(fitDecided, "license_use: project", "license_use: blueprint", 1), "cases: 2/3, why: 漏掉闰年", "cases: 3/3, out: license, why: GPL", 1),
		"vulns in fit": strings.Replace(strings.Replace(fitDecided, "vulns: none", "vulns: GO-2025-0001", 1), "cases: 2/3, why: 漏掉闰年", "cases: 3/3, out: vulns, why: 有未修的漏洞", 1),
	} {
		if errs, inc := incomplete(t, body); len(errs) != 0 || len(inc) != 0 {
			t.Errorf("a candidate passing every case with a hard flaw (%s): errors %q, incomplete %q", name, errs, inc)
		}
	}
	silent := strings.Replace(fitDecided, ", note: 适配已定，不测", "", 1)
	if errs := strings.Join(read(t, silent, nil), "\n"); !strings.Contains(errs, "chosen without readings") {
		t.Errorf("fit decided but no note saying so: %q", errs)
	}
	twoFit := strings.Replace(fitDecided, "cases: 2/3, why: 漏掉闰年", "cases: 3/3, out: slower, why: 慢", 1)
	if errs := strings.Join(read(t, twoFit, nil), "\n"); !strings.Contains(errs, "chosen without readings") {
		t.Errorf("two candidates passing fit, the chosen one unmeasured: %q", errs)
	}
	slowRewrite := strings.Replace(fitDecided, "rewrite: {condition: flawed, why: lib 漏掉闰年}", "rewrite: {condition: slow, why: lib 太慢}", 1)
	slowRewrite = strings.Replace(slowRewrite, "cases: 2/3, why: 漏掉闰年", "cases: 3/3, out: slower, why: 太慢", 1)
	if _, inc := incomplete(t, slowRewrite); !strings.Contains(strings.Join(inc, "\n"), "rewrite slow") {
		t.Errorf("a rewrite for speed without readings of the candidate: %q", inc)
	}
}

// A candidate passing every case and dropped for its behaviour needs a case it fails, so a test guards the choice
// (launchpad docs/platform/gears.md section 2.3); out says why a candidate passing every case lost.
func TestCandidatePassingEveryCaseSaysWhyItLost(t *testing.T) {
	behaviour := strings.Replace(complete, "mem: [9], out: slower, why: 慢约 3 倍}", "mem: [9], why: 缺黑点补偿}", 1)
	if _, inc := incomplete(t, behaviour); !strings.Contains(strings.Join(inc, "\n"), `"zint" passes every case`) {
		t.Errorf("a candidate passing every case without out: %q", inc)
	}
	failing := strings.Replace(behaviour, "cases: 3/3, ns: [30, 31]", "cases: 2/3, ns: [30, 31]", 1)
	if errs, inc := incomplete(t, failing); len(errs) != 0 || len(inc) != 0 {
		t.Errorf("a candidate dropped for a case it fails: errors %q, incomplete %q", errs, inc)
	}
	inProgress := strings.Replace(behaviour, "status: 已发布", "status: 进行中", 1)
	if _, inc := incomplete(t, inProgress); len(inc) != 0 {
		t.Errorf("a part still being compared: %q", inc)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"unknown out":   {"out: slower, why: 慢约 3 倍", "out: behaviour, why: 慢约 3 倍", `out "behaviour" is not one of`},
		"chosen out":    {"chosen: true}", "chosen: true, out: slower}", "chosen and out"},
		"unknown state": {"status: 已发布", "status: 完成", `status="完成"`},
	} {
		if errs := strings.Join(read(t, strings.Replace(complete, tc.from, tc.to, 1), nil), "\n"); !strings.Contains(errs, tc.want) {
			t.Errorf("%s: errors %q do not mention %q", name, errs, tc.want)
		}
	}
}

// The own implementation's load readings are recorded once a part is decided, also when the timing gate exempts the
// part (launchpad docs/platform/gears.md section 2.3): the project picks the units to load lazily by them. They come
// from bench/load, so a Gear without it has none to record.
func TestLoadReadingsOnceDecided(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bench", "load"), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(body string) []string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "candidates.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		f, errs := Read(dir, nil)
		if len(errs) != 0 {
			t.Fatalf("errors %q", errs)
		}
		return f.Incomplete()
	}
	if inc := strings.Join(write(fitDecided), "\n"); !strings.Contains(inc, "load: no readings") {
		t.Errorf("a decided part without load readings: %q", inc)
	}
	withLoad := strings.Replace(fitDecided, "functions:", "load:\n  all: {ns: [10], mem: [100]}\nfunctions:", 1)
	if inc := write(withLoad); len(inc) != 0 {
		t.Errorf("load readings from one round: %q", inc)
	}
	if inc := write(strings.Replace(fitDecided, "status: 已发布", "status: 进行中", 1)); len(inc) != 0 {
		t.Errorf("nothing decided yet: %q", inc)
	}
	if _, inc := incomplete(t, fitDecided); len(inc) != 0 {
		t.Errorf("no bench/load: %q", inc)
	}
}
