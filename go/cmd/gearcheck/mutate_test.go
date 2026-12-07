package main

import (
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestMutationTargets(t *testing.T) {
	tracked := []string{"gear.go", "gear_test.go", "ops/a.go", "ops/a_test.go", "ops/b.go", "ops/sub/c.go", "gen/x.go", "bench/ops/d.go"}
	if got := mutationTargets(nil, tracked); !slices.Equal(got, []string{"ops/a.go", "ops/b.go", "ops/sub/c.go"}) {
		t.Errorf("every own ops/ file: %v", got)
	}
	changed := []string{"README.md", "ops/a_test.go", "ops/b.go", "gen/x.go", "ops/gone.go"}
	if got := mutationTargets(changed, tracked); !slices.Equal(got, []string{"ops/b.go"}) {
		t.Errorf("the own ops/ files changed since the last check: %v", got)
	}
	if got := mutationTargets([]string{"README.md"}, tracked); len(got) != 0 {
		t.Errorf("no ops/ file changed: %v", got)
	}
}

func TestMutationExclusion(t *testing.T) {
	tracked := []string{"gear.go", "ops/a.go", "ops/b.go", "ops/a+b.go"}
	re := regexp.MustCompile(mutationExclusion([]string{"ops/b.go"}, tracked))
	for _, f := range tracked {
		if re.MatchString(f) == (f == "ops/b.go") {
			t.Errorf("%s: excluded %v", f, re.MatchString(f))
		}
	}
	if re.MatchString("ops/b.go.bak") || !re.MatchString("ops/a+b.go") {
		t.Error("the pattern is not anchored or not quoted")
	}
}

func TestSurvivors(t *testing.T) {
	result := `{"go_module":"m","files":[{"file_name":"ops/b.go","mutations":[
{"type":"ARITHMETIC_BASE","status":"KILLED","line":3,"column":2},
{"type":"CONDITIONALS_BOUNDARY","status":"LIVED","line":7,"column":9},
{"type":"INVERT_LOGICAL","status":"NOT COVERED","line":12,"column":4},
{"type":"ARITHMETIC_BASE","status":"TIMED OUT","line":20,"column":1}]}],"mutants_total":4}`
	lived, uncovered, err := survivors(strings.NewReader(result))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ops/b.go:7:9 CONDITIONALS_BOUNDARY"}; !slices.Equal(lived, want) {
		t.Errorf("lived %v", lived)
	}
	if want := []string{"ops/b.go:12:4 INVERT_LOGICAL"}; !slices.Equal(uncovered, want) {
		t.Errorf("not covered %v", uncovered)
	}
}

func TestEquivalentMutantsExplainedInTheCode(t *testing.T) {
	src := map[string]string{"ops/b.go": "package ops\n\n" +
		"func f(n int) bool {\n" +
		"\t// equivalent mutant: CONDITIONALS_BOUNDARY: n == 18 takes the general path, which writes the same text\n" +
		"\tif n <= 18 {\n" +
		"\t\treturn n > 0 // equivalent mutant: CONDITIONALS_NEGATION, CONDITIONALS_BOUNDARY: callers pass n > 0\n" +
		"\t}\n" +
		"\treturn n < 3\n" +
		"}\n"}
	read := func(f string) ([]byte, error) { return []byte(src[f]), nil }
	lived := []string{
		"ops/b.go:5:7 CONDITIONALS_BOUNDARY",
		"ops/b.go:5:7 CONDITIONALS_NEGATION",
		"ops/b.go:6:12 CONDITIONALS_BOUNDARY",
		"ops/b.go:8:11 CONDITIONALS_BOUNDARY",
	}
	open, explained, err := equivalents(lived, read)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ops/b.go:5:7 CONDITIONALS_NEGATION", "ops/b.go:8:11 CONDITIONALS_BOUNDARY"}; !slices.Equal(open, want) {
		t.Errorf("still open %v, want %v (an explanation covers the operators it names, on its line or the line below)", open, want)
	}
	if len(explained) != 2 {
		t.Errorf("explained %v", explained)
	}
}

func TestMutantTestProcessesGetTheMemoryCap(t *testing.T) {
	restore, err := capMemory(3 << 30)
	if err != nil {
		t.Fatal(err)
	}
	got, err := exec.Command("sh", "-c", "ulimit -v").Output()
	restore()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "3145728" {
		t.Errorf("a process started under the cap has ulimit -v %s KiB, want 3145728", got)
	}
	after, err := exec.Command("sh", "-c", "ulimit -v").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(after)) == "3145728" {
		t.Error("the cap stays after restore")
	}
}
