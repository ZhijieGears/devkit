package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZhijieGears/devkit/go/internal/benchlist"
)

const doc = `lang: go
functions:
  一个很长的功能名：校验与解析（按国家；例如 A、B）:
    - part: 身份证
      refs: [{title: GB 11643-1999, url: "https://example.com/a?b=c"}]
      candidates:
        - {own: true, lang: go, cases: 1/2, ns: [1, 2], cpu: [1, 2], alloc: [0, 0], mem: [5, 6], chosen: true, note: 旧}
        - {name: lib, project: https://example.com/lib, version: v1.0.0, lang: go, license: MIT, why: 慢}
        - {name: lib, form: wasm, why: 更慢}
    - part: two words
      candidates:
        - {own: true, lang: go}
`

func TestSetReadingsChangesOnlyTheReadings(t *testing.T) {
	r := func(c string, n int64) *Reading {
		return &Reading{Cases: c, NS: []int64{n, n + 1}, CPU: []int64{n, n}, Alloc: []int64{8, 8}, Mem: []int64{100}}
	}
	out, err := setReadings([]byte(doc), map[[2]string]*Reading{
		{"身份证", own}:        r("2/2", 10),
		{"身份证", "lib"}:      r("1/2", 20),
		{"身份证", "lib@wasm"}: r("1/2", 40),
		{"two words", own}:  r("", 30),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"cases: 1/2, ns: [1, 2], cpu: [1, 2], alloc: [0, 0], mem: [5, 6], chosen",
		"cases: 2/2, ns: [10, 11], cpu: [10, 10], alloc: [8, 8], mem: [100], chosen",
		"license: MIT, why: 慢}", "license: MIT, cases: 1/2, ns: [20, 21], cpu: [20, 20], alloc: [8, 8], mem: [100], why: 慢}",
		"{name: lib, form: wasm, why: 更慢}", "{name: lib, form: wasm, cases: 1/2, ns: [40, 41], cpu: [40, 40], alloc: [8, 8], mem: [100], why: 更慢}",
		"{own: true, lang: go}", "{own: true, lang: go, ns: [30, 31], cpu: [30, 30], alloc: [8, 8], mem: [100]}",
	).Replace(doc)
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestSetReadingsNeedsTheEntry(t *testing.T) {
	_, err := setReadings([]byte(doc), map[[2]string]*Reading{{"身份证", "other"}: {NS: []int64{1, 1}}})
	if err == nil || !strings.Contains(err.Error(), "身份证 / other") {
		t.Errorf("err = %v", err)
	}
}

func TestWritableBeforeMeasuring(t *testing.T) {
	block := doc + `    - part: block style
      candidates:
        - own: true
          lang: go
        - name: blk
          lang: go
`
	cands := []Candidate{{Part: "身份证", Name: own}, {Part: "身份证", Name: "lib"}, {Part: "two words", Name: own}, {Part: "block style", Name: own}, {Part: "block style", Name: "blk"}}
	natives := []benchlist.Native{{Part: "身份证", Candidate: "lib@wasm"}}
	err := writable([]byte(block), cands, natives)
	if err == nil {
		t.Fatal("block-style rows taken as writable")
	}
	for _, want := range []string{"block style / 自己写", "block style / blk", "one-line flow mapping"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "身份证") || strings.Contains(err.Error(), "two words") {
		t.Errorf("%q names writable rows", err)
	}
	if err := writable([]byte(doc), cands[:3], natives); err != nil {
		t.Errorf("one-line rows: %v", err)
	}
}

const round1 = `# commit abc; 2026-12-04T00:00:00Z
BenchmarkCheck/two_words/c0-12   	 1000	 0 ns/op	 40.00 B/value	 2.000 allocs/value	 99.00 cpu-ns/value	 100.0 ns/value
BenchmarkCheck/two_words/c0-12   	 1000	 0 ns/op	 40.00 B/value	 2.000 allocs/value	 97.00 cpu-ns/value	 90.0 ns/value
BenchmarkCheck/two_words/c0-12   	 1000	 0 ns/op	 40.00 B/value	 2.000 allocs/value	 98.00 cpu-ns/value	 95.0 ns/value
footprint baseline heap_bytes 1000
footprint own heap_bytes 1500
`

func TestSummariseTakesMediansAndHeapAboveBaseline(t *testing.T) {
	r1, err := parseRound(strings.NewReader(round1))
	if err != nil {
		t.Fatal(err)
	}
	r2, _ := parseRound(strings.NewReader(strings.Split(round1, "footprint")[0]))
	cases, _ := parseCases(strings.NewReader("    compare_test.go:62: CASES\ttwo words\t自己写\t3/3\twrong []\n"))
	got, _, err := summarise([]Candidate{{Part: "two words", Name: own, Footprint: "own"}}, []round{r1, r2}, cases)
	if err != nil {
		t.Fatal(err)
	}
	r := got[[2]string{"two words", own}]
	if r.Cases != "3/3" || r.NS[0] != 95 || r.CPU[0] != 98 || r.Alloc[0] != 40 || len(r.Mem) != 1 || r.Mem[0] != 500 {
		t.Errorf("reading = %+v", r)
	}
	if _, _, err := summarise([]Candidate{{Part: "other", Name: own, Footprint: "own"}}, []round{r1, r2}, cases); err == nil {
		t.Error("a candidate missing from the rounds was not reported")
	}
	if _, _, err := summarise([]Candidate{{Part: "two words", Name: own, Footprint: "own"}}, []round{r2, r1}, cases); err == nil || !strings.Contains(err.Error(), "round 1 lacks the footprint") {
		t.Errorf("a first round without footprints: %v", err)
	}
}

const sameRound = `BenchmarkX/p/c0-12 	1 	0 ns/op 	10.0 B/value 	20.0 cpu-ns/value 	30.0 ns/value
BenchmarkX/p/c1-12 	1 	0 ns/op 	11.0 B/value 	21.0 cpu-ns/value 	31.0 ns/value
BenchmarkX/p/c0on1-12 	1 	0 ns/op 	12.0 B/value 	22.0 cpu-ns/value 	32.0 ns/value
BenchmarkX/p/c1on1-12 	1 	0 ns/op 	13.0 B/value 	23.0 cpu-ns/value 	33.0 ns/value
footprint baseline heap_bytes 100
footprint own heap_bytes 150
footprint lib heap_bytes 120
load-all ns 900 cpu 950 heap_bytes 5000
load-all ns 1100 cpu 1150 heap_bytes 5000
load-all ns 1000 cpu 1050 heap_bytes 5000
load-unit country-ES ns 70 cpu 80 heap_bytes 300
load-unit a ns 10 cpu 20 heap_bytes 0
`

func TestSameCaseReadings(t *testing.T) {
	r, err := parseRound(strings.NewReader(sameRound))
	if err != nil {
		t.Fatal(err)
	}
	cands := []Candidate{{Part: "p", Index: 0, Name: own, Footprint: "own"}, {Part: "p", Index: 1, Name: "lib", Footprint: "lib"}}
	got, _, err := summarise(cands, []round{r, r}, map[[2]string]string{{"p", own}: "3/3", {"p", "lib"}: "2/3"})
	if err != nil {
		t.Fatal(err)
	}
	s := got[[2]string{"p", "lib"}].Same
	if s == nil || s.NS[0] != 33 || s.CPU[1] != 23 || s.Alloc[0] != 13 || s.Own.NS[0] != 32 || s.Own.Alloc[1] != 12 || got[[2]string{"p", own}].Same != nil {
		t.Errorf("same = %+v", s)
	}
	notNamed, _ := parseRound(strings.NewReader(strings.ReplaceAll(strings.ReplaceAll(sameRound, "c0on1", "c0"), "c1on1", "c1")))
	if got, _, err := summarise(cands, []round{notNamed, notNamed}, map[[2]string]string{{"p", "lib"}: "2/3"}); err != nil || got[[2]string{"p", "lib"}].Same != nil {
		t.Errorf("a candidate not named for the same-case comparison: %v %+v", err, got[[2]string{"p", "lib"}])
	}
	missing, _ := parseRound(strings.NewReader(strings.ReplaceAll(sameRound, "c0on1", "c0")))
	if _, _, err := summarise(cands, []round{missing, missing}, map[[2]string]string{{"p", "lib"}: "2/3"}); err == nil || !strings.Contains(err.Error(), "c0on1") {
		t.Errorf("a missing same-case run of the own implementation: %v", err)
	}
	out, err := setReadings([]byte(doc), map[[2]string]*Reading{{"身份证", "lib"}: got[[2]string{"p", "lib"}]})
	if err != nil {
		t.Fatal(err)
	}
	line := "license: MIT, cases: 2/3, ns: [31, 31], cpu: [21, 21], alloc: [11, 11], mem: [20], same: {ns: [33, 33], cpu: [23, 23], alloc: [13, 13], own: {ns: [32, 32], cpu: [22, 22], alloc: [12, 12]}}, why: 慢}"
	if !strings.Contains(string(out), line) {
		t.Fatalf("got\n%s", out)
	}
	again, err := setReadings(out, map[[2]string]*Reading{{"身份证", "lib"}: {Cases: "3/3", NS: []int64{1, 1}, CPU: []int64{1, 1}, Alloc: []int64{1, 1}, Mem: []int64{1}}})
	if err != nil || !strings.Contains(string(again), "license: MIT, cases: 3/3, ns: [1, 1], cpu: [1, 1], alloc: [1, 1], mem: [1], why: 慢}") {
		t.Errorf("rewriting drops the old same-case readings: %v\n%s", err, again)
	}
}

func TestLoadReadings(t *testing.T) {
	r, err := parseRound(strings.NewReader(sameRound))
	if err != nil {
		t.Fatal(err)
	}
	l, err := summariseLoad([]round{r, {}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := setLoad([]byte(doc), l)
	if err != nil {
		t.Fatal(err)
	}
	block := "lang: go\nload:\n  all: {ns: [1000], mem: [5000]}\n  units:\n" +
		"    - {unit: a, ns: [10], cpu: [20], mem: [0]}\n    - {unit: country-ES, ns: [70], cpu: [80], mem: [300]}\nfunctions:\n"
	if string(out) != strings.Replace(doc, "lang: go\nfunctions:\n", block, 1) {
		t.Fatalf("added:\n%s", out)
	}
	l.All.NS = []int64{1}
	l.Units = l.Units[:1]
	again, err := setLoad(out, l)
	want := strings.Replace(doc, "lang: go\nfunctions:\n", "lang: go\nload:\n  all: {ns: [1], mem: [5000]}\n  units:\n    - {unit: a, ns: [10], cpu: [20], mem: [0]}\nfunctions:\n", 1)
	if err != nil || string(again) != want {
		t.Errorf("replaced: %v\n%s", err, again)
	}
	if l, err := summariseLoad([]round{{}, {}}); l != nil || err != nil {
		t.Errorf("rounds without load readings: %v %v", l, err)
	}
}

func TestNativeReadings(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll(filepath.Join("bench", "lang"), 0o750); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho compiling >&2\necho 'criterion says hello'\nfor i in 1 2 3; do echo \"value 1$i.5 2$i 3\"; done\n" +
		"[ \"$GEARBENCH_MEM\" = 1 ] && echo 'mem 4096'\necho \"cases 2/3\"\necho \"count $GEARBENCH_COUNT\"\n"
	if err := os.WriteFile(filepath.Join("bench", "lang", "native.sh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	n := benchlist.Native{Part: "two words", Candidate: "qrcode", Dir: "lang", Run: []string{"sh", "native.sh"}}
	var r1, r2 strings.Builder
	if err := runNative(&r1, n, 5, true); err != nil {
		t.Fatal(err)
	}
	if err := runNative(&r2, n, 5, false); err != nil {
		t.Fatal(err)
	}
	if want := "native\ttwo words\tqrcode\tvalue 11.5 21 3\n"; !strings.HasPrefix(r1.String(), want) || strings.Contains(r1.String(), "hello") {
		t.Fatalf("round file lines:\n%s", r1.String())
	}
	if strings.Contains(r2.String(), "mem") {
		t.Errorf("memory measured after the first round:\n%s", r2.String())
	}
	rounds := make([]round, 2)
	for i, s := range []string{r1.String(), r2.String()} {
		var err error
		if rounds[i], err = parseRound(strings.NewReader("# header\n" + s + "# other programs used 0.10 cores during the round\n")); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := summariseNative([]benchlist.Native{n}, rounds)
	if err != nil {
		t.Fatal(err)
	}
	r := got[[2]string{"two words", "qrcode"}]
	if r.Cases != "2/3" || r.NS[0] != 12 || r.NS[1] != 12 || r.CPU[0] != 22 || r.Alloc[1] != 3 || len(r.Mem) != 1 || r.Mem[0] != 4096 {
		t.Errorf("reading = %+v", r)
	}
	if _, _, err := summariseNative([]benchlist.Native{n}, []round{rounds[1], rounds[0]}); err == nil || !strings.Contains(err.Error(), "round 1 lacks the mem") {
		t.Errorf("a first round without mem: %v", err)
	}
	other := benchlist.Native{Part: "two words", Candidate: "other"}
	if _, _, err := summariseNative([]benchlist.Native{other}, rounds); err == nil {
		t.Error("a native candidate missing from the rounds was not reported")
	}
	if err := runNative(io.Discard, benchlist.Native{Part: "p", Candidate: "c", Run: []string{"false"}}, 1, true); err == nil {
		t.Error("a failing command was not reported")
	}
}

func TestSetReadingsOfAnUntimedCandidateWritesOnlyCases(t *testing.T) {
	out, err := setReadings([]byte(doc), map[[2]string]*Reading{{"身份证", own}: {Cases: "2/2"}})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(doc, "cases: 1/2, ns: [1, 2], cpu: [1, 2], alloc: [0, 0], mem: [5, 6], chosen", "cases: 2/2, chosen", 1)
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}
