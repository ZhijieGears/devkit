package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/ZhijieGears/devkit/go/internal/benchlist"
)

const belowRound = `BenchmarkCheck/p/c0-12 	1 	0 ns/op 	10.0 B/value 	20.0 cpu-ns/value 	30.0 ns/value
BenchmarkCheck/p/c1-12 	1 	0 ns/op 	11.0 B/value 	21.0 cpu-ns/value 	31.0 ns/value
footprint baseline heap_bytes 1000
footprint own heap_bytes 1000
footprint lib heap_bytes 900
native	p	rs	value 40 41 -5
native	p	rs	mem -300
native	p	rs	cases 3/3
`

var (
	belowCands   = []Candidate{{Part: "p", Index: 0, Name: own, Footprint: "own"}, {Part: "p", Index: 1, Name: "lib", Footprint: "lib"}}
	belowNatives = []benchlist.Native{{Part: "p", Candidate: "rs"}}
	belowCases   = map[[2]string]string{{"p", own}: "3/3", {"p", "lib"}: "2/3"}
)

func TestBelowBaselineIsNamedNotHidden(t *testing.T) {
	r, err := parseRound(strings.NewReader(belowRound))
	if err != nil {
		t.Fatal(err)
	}
	got, warnings, err := summarise(belowCands, []round{r, r}, belowCases)
	if err != nil {
		t.Fatal(err)
	}
	if got[[2]string{"p", own}].Mem[0] != 0 || got[[2]string{"p", "lib"}].Mem[0] != 0 {
		t.Errorf("mem = %v, %v", got[[2]string{"p", own}].Mem, got[[2]string{"p", "lib"}].Mem)
	}
	want := []string{"p / lib: footprint lib 900 B is below baseline 1000 B: written as 0 (gearbench -check tells run-to-run noise from wrong footprint programs)"}
	if !slices.Equal(warnings, want) {
		t.Errorf("warnings = %q, want %q (a footprint equal to the baseline is a real 0)", warnings, want)
	}
	nr, warnings, err := summariseNative(belowNatives, []round{r, r})
	if err != nil {
		t.Fatal(err)
	}
	if n := nr[[2]string{"p", "rs"}]; n.Mem[0] != 0 || n.Alloc[0] != 0 || n.Alloc[1] != 0 {
		t.Errorf("native = %+v", n)
	}
	want = []string{
		"p / rs: native mem -300 B is below its baseline: written as 0, check the native command",
		"p / rs: native alloc -5 B/value is below its baseline: written as 0, check the native command",
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("native warnings = %q, want %q", warnings, want)
	}
}

func TestJudgeCheck(t *testing.T) {
	r, err := parseRound(strings.NewReader(belowRound))
	if err != nil {
		t.Fatal(err)
	}
	report, problems := judgeCheck(belowCands, belowNatives, r, belowCases)
	wantReport := []string{"p / 自己写: cases 3/3, footprint +0 B", "p / lib: cases 2/3, footprint lib 900 B, baseline 1000 B (spread 0 B)", "p / rs: cases 3/3, mem -300 B, alloc -5 B/value"}
	if !slices.Equal(report, wantReport) {
		t.Errorf("report = %q", report)
	}
	wantProblems := []string{
		"p / lib: footprint lib 900 B is below baseline 1000 B by more than the run-to-run spread (0 B): the footprint programs are wrong (a baseline must not be heavier than a candidate)",
		"p / rs: native mem -300 B is below its baseline: the native command is wrong",
		"p / rs: native alloc -5 B/value is below its baseline: the native command is wrong",
	}
	if !slices.Equal(problems, wantProblems) {
		t.Errorf("problems = %q", problems)
	}
	noisy, _ := parseRound(strings.NewReader(belowRound + "footprint baseline heap_bytes 1200\nfootprint baseline heap_bytes 1100\nfootprint lib heap_bytes 1000\nfootprint lib heap_bytes 980\nfootprint own heap_bytes 1300\nfootprint own heap_bytes 1250\n"))
	report, problems = judgeCheck(belowCands, nil, noisy, belowCases)
	wantReport = []string{"p / 自己写: cases 3/3, footprint +150 B", "p / lib: cases 2/3, footprint +0 B (120 B below the baseline, within its run-to-run spread of 200 B)"}
	if !slices.Equal(report, wantReport) || len(problems) != 0 {
		t.Errorf("within the spread: report %q, problems %q", report, problems)
	}
	missing, _ := parseRound(strings.NewReader("footprint baseline heap_bytes 1000\nfootprint own heap_bytes 1200\n"))
	_, problems = judgeCheck(belowCands[:1], []benchlist.Native{{Part: "p", Candidate: "py"}}, missing, map[[2]string]string{})
	wantProblems = []string{
		"p / 自己写: no CASES line from the correctness test",
		"p / 自己写: the benchmark did not run c0",
		"p / py: the native command printed no value, mem or cases line",
	}
	if !slices.Equal(problems, wantProblems) {
		t.Errorf("problems = %q", problems)
	}
}

// A part decided by fit has candidates without footprint programs: it is not timed, so -check says that instead of
// failing to build ./footprint/.
func TestCheckNamesCandidatesWithoutFootprint(t *testing.T) {
	err := needFootprints([]Candidate{{Part: "p", Name: "自己写", Footprint: "own"}, {Part: "q", Name: "自己写"}})
	if err == nil || !strings.Contains(err.Error(), "q / 自己写") || !strings.Contains(err.Error(), "-load") {
		t.Errorf("got %v, want q / 自己写 named and the parts pointed to -load", err)
	}
	if err := needFootprints([]Candidate{{Part: "p", Name: "a", Footprint: "a"}}); err != nil {
		t.Errorf("every candidate has a footprint: %v", err)
	}
}
