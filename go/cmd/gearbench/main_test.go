package main

import (
	"strings"
	"testing"
)

const doc = `lang: go
functions:
  一个很长的功能名：校验与解析（按国家；例如 A、B）:
    - part: 身份证
      refs: [{title: GB 11643-1999, url: "https://example.com/a?b=c"}]
      candidates:
        - {own: true, lang: go, cases: 1/2, ns: [1, 2], cpu: [1, 2], alloc: [0, 0], mem: [5, 6], chosen: true, note: 旧}
        - {name: lib, project: https://example.com/lib, version: v1.0.0, lang: go, license: MIT, why: 慢}
    - part: two words
      candidates:
        - {own: true, lang: go}
`

func TestSetReadingsChangesOnlyTheReadings(t *testing.T) {
	r := func(c string, n int64) *Reading {
		return &Reading{Cases: c, NS: []int64{n, n + 1}, CPU: []int64{n, n}, Alloc: []int64{8, 8}, Mem: []int64{100, 120}}
	}
	out, err := setReadings([]byte(doc), map[[2]string]*Reading{
		{"身份证", own}:       r("2/2", 10),
		{"身份证", "lib"}:     r("1/2", 20),
		{"two words", own}: r("", 30),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"cases: 1/2, ns: [1, 2], cpu: [1, 2], alloc: [0, 0], mem: [5, 6], chosen",
		"cases: 2/2, ns: [10, 11], cpu: [10, 10], alloc: [8, 8], mem: [100, 120], chosen",
		"license: MIT, why: 慢}", "license: MIT, cases: 1/2, ns: [20, 21], cpu: [20, 20], alloc: [8, 8], mem: [100, 120], why: 慢}",
		"{own: true, lang: go}", "{own: true, lang: go, ns: [30, 31], cpu: [30, 30], alloc: [8, 8], mem: [100, 120]}",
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
	r2, _ := parseRound(strings.NewReader(strings.ReplaceAll(round1, "1500", "900")))
	cases, _ := parseCases(strings.NewReader("    compare_test.go:62: CASES\ttwo words\t自己写\t3/3\twrong []\n"))
	got, err := summarise([]Candidate{{Part: "two words", Name: own, Footprint: "own"}}, []round{r1, r2}, cases)
	if err != nil {
		t.Fatal(err)
	}
	r := got[[2]string{"two words", own}]
	if r.Cases != "3/3" || r.NS[0] != 95 || r.CPU[0] != 98 || r.Alloc[0] != 40 || r.Mem[0] != 500 || r.Mem[1] != 0 {
		t.Errorf("reading = %+v", r)
	}
	if _, err := summarise([]Candidate{{Part: "other", Name: own, Footprint: "own"}}, []round{r1, r2}, cases); err == nil {
		t.Error("a candidate missing from the rounds was not reported")
	}
}
