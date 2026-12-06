package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const trace = `init internal/bytealg @0 ms, 0 ms clock, 0 bytes, 0 allocs
init unicode @0.1 ms, 0.02 ms clock, 13280 bytes, 20 allocs
init example.com/lib @0.2 ms, 0 ms clock, 4096 bytes, 9 allocs
init example.com/tables @0.2 ms, 0 ms clock, 20000 bytes, 9 allocs
init example.com/big @0.2 ms, 0 ms clock, 90000 bytes, 9 allocs
init example.com/shared @0.2 ms, 0 ms clock, 3000 bytes, 9 allocs
init example.com/small @0.2 ms, 0 ms clock, 256 bytes, 2 allocs
init example.com/gear/gen @1.3 ms, 0 ms clock, 2048 bytes, 14 allocs
init example.com/gear/ops @2.1 ms, 0.57 ms clock, 298936 bytes, 1558 allocs
init example.com/gear/data @2.1 ms, 0 ms clock, 200 bytes, 1 allocs
init github.com/ZhijieGears/other/v3/gen @2.2 ms, 0 ms clock, 8640 bytes, 60 allocs
init github.com/ZhijieGears/other/v3/ops @2.2 ms, 0 ms clock, 100 bytes, 1 allocs
`

func TestJudgeInit(t *testing.T) {
	allocs, err := parseInitTrace(strings.NewReader(trace))
	if err != nil || len(allocs) != 12 {
		t.Fatalf("%v %v", allocs, err)
	}
	shared, err := parseExemptions("shared", strings.NewReader("# c\nexample.com/shared 4KiB ogen\nexample.com/unused 1KiB other Gears\n"))
	if err != nil {
		t.Fatal(err)
	}
	gear, err := parseExemptions("gear", strings.NewReader("example.com/big 64KiB tables\nexample.com/small 1KiB once big\nexample.com/gear/ops 1MiB mine\n"))
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]contractShape{"example.com/gear/gen": {operations: 6}}
	other := contractShape{operations: 17, patterns: 1}
	got := judgeInit(allocs, "example.com/gear", gens(own, "github.com/ZhijieGears/other/v3/gen", other), shared, gear)
	want := []string{
		"example.com/tables allocates 20000 B in 9 allocs at init, above 16384 B: replace it, or give the reason in init-allocations.txt (the maintainer decides)",
		"example.com/big allocates 90000 B at init, more than the 65536 B its exemption allows: review the reason again",
		"example.com/gear/ops allocates 298936 B in 1558 allocs at init, above its limit of 256 B: build it in a load unit instead (launchpad docs/platform/performance.md section 2)",
		"init-allocations.txt: example.com/small no longer allocates more than 16384 B at init (or is gone): remove its line",
		"init-allocations.txt: example.com/gear/ops is the Gear's own package; its own packages cannot be exempted",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	if got := judgeInit(allocs, "example.com/gear", gens(map[string]contractShape{"example.com/gear/gen": {operations: 3}}, "github.com/ZhijieGears/other/v3/gen", other), shared, gear); !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "example.com/gear/gen allocates 2048 B") }) {
		t.Errorf("gen above 256 B + 3 × 512 B passed: %v", got)
	}
	got = judgeInit(allocs, "example.com/gear", gens(own, "github.com/ZhijieGears/other/v3/gen", contractShape{operations: 16}), shared, gear)
	if want := "github.com/ZhijieGears/other/v3/gen allocates 8640 B in 60 allocs at init, above the 8448 B its Gear's contract allows (16 operations, 0 patterns): build it in a load unit instead (launchpad docs/platform/performance.md section 2)"; !slices.Contains(got, want) {
		t.Errorf("a needed Gear's gen above its own contract's allowance passed:\n%s", strings.Join(got, "\n"))
	}
	got = judgeInit(allocs, "example.com/gear", own, shared, gear)
	if slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "github.com/ZhijieGears/other/v3/gen") }) {
		t.Errorf("the gen of a Gear not in needs is judged as a package outside the Gear, under 16 KiB: %v", got)
	}
}

// Every package outside the Gear and the gen code of Gears together allocate at most 1 MiB at init, exempted or not.
func TestThirdPartyInitTotal(t *testing.T) {
	allocs := []initAlloc{
		{"example.com/a", 600 << 10, 1},
		{"example.com/b", 500 << 10, 1},
		{"example.com/c", 16 << 10, 1},
		{"unicode", 900 << 10, 1},
		{"example.com/gear/gen", 2048, 1},
	}
	gear, err := parseExemptions("gear", strings.NewReader("example.com/a 1MiB tables\nexample.com/b 1MiB tables\n"))
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]contractShape{"example.com/gear/gen": {operations: 6}}
	got := judgeInit(allocs, "example.com/gear", own, nil, gear)
	want := "packages outside the Gear allocate 1142784 B at init together, above 1048576 B: replace the biggest (example.com/a 614400 B, example.com/b 512000 B, example.com/c 16384 B)"
	if !slices.Equal(got, []string{want}) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	if got := judgeInit(allocs[1:], "example.com/gear", own, nil, gear[1:]); len(got) != 0 {
		t.Errorf("within the total: %v", got)
	}
}

func gens(m map[string]contractShape, pkg string, c contractShape) map[string]contractShape {
	out := maps.Clone(m)
	out[pkg] = c
	return out
}

func TestNeededGens(t *testing.T) {
	dirs := map[string]string{}
	for module, doc := range map[string]string{
		"github.com/ZhijieGears/other/v3": "paths:\n  /a: {post: {}}\n  /b: {post: {}}\ncomponents: {schemas: {A: {type: string, pattern: '^[A-Z]{2}$'}}}\n",
		"github.com/ZhijieGears/first":    "paths:\n  /a: {post: {}}\n",
	} {
		dir := filepath.Join(t.TempDir(), "contract")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		dirs[module] = filepath.Dir(dir)
	}
	manifest := []byte("name: g\nneeds:\n  - {gear: other, major: 3}\n  - {gear: first, major: 1}\n  - {gear: remote, major: 2}\n")
	got, err := neededGens(manifest, func(module string) (string, bool) { d, ok := dirs[module]; return d, ok })
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]contractShape{
		"github.com/ZhijieGears/other/v3/gen": {operations: 2, patterns: 1},
		"github.com/ZhijieGears/first/gen":    {operations: 1},
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestExemptionsNeedSizeAndReason(t *testing.T) {
	for _, line := range []string{"example.com/a 4KiB", "example.com/a 4KB why", "example.com/a -1B why"} {
		if _, err := parseExemptions("x", strings.NewReader(line)); err == nil {
			t.Errorf("%q accepted", line)
		}
	}
	if _, err := parseExemptions("x", strings.NewReader(string(initAllocationsShared))); err != nil {
		t.Error(err)
	}
}

func TestShape(t *testing.T) {
	doc := "paths:\n  /a: {post: {}, get: {}, parameters: []}\n  /b: {post: {}}\ncomponents:\n  schemas:\n" +
		"    A: {type: string, pattern: '^[A-Z]{2}$'}\n    B: {type: string, pattern: '^[A-Z]{2}$', example: {pattern: x}}\n" +
		"    C: {type: object, patternProperties: {'^x-': {type: string}}}\n"
	c, err := shape([]byte(doc))
	if err != nil || c != (contractShape{operations: 3, patterns: 2}) {
		t.Errorf("%+v %v", c, err)
	}
}

// The first os.Getenv copies the whole environment into a map, and inittrace counts that map against
// whichever package's init reads the environment first, so a reading taken in the caller's environment
// grows with the number of variables (13 KiB more on a GitHub runner than on a laptop).
func TestInitTraceIgnoresTheCallersEnvironment(t *testing.T) {
	dir := t.TempDir()
	src := "package main\n\nimport \"os\"\n\nvar v = os.Getenv(\"GEAR_NOT_SET\")\n\nfunc main() { _ = v }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/envprobe\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "probe")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v: %s", err, out)
	}
	for i := range 2000 {
		t.Setenv(fmt.Sprintf("GEAR_FILLER_%d", i), strings.Repeat("x", 40))
	}
	trace, err := runInitTrace(bin)
	if err != nil {
		t.Fatal(err)
	}
	allocs, err := parseInitTrace(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range allocs {
		if a.pkg == "main" && a.bytes > 1024 {
			t.Fatalf("main allocates %d B at init in a 2000-variable environment: the reading depends on the caller's environment", a.bytes)
		}
	}
}
