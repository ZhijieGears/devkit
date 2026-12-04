package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Candidate struct {
	Part, Name, Footprint string
	Index                 int
}

type Reading struct {
	Cases               string
	NS, CPU, Alloc, Mem []int64
}

const own = "自己写"

func parseList(r io.Reader) ([]Candidate, error) {
	var out []Candidate
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("list: %q is not part, index, candidate and footprint separated by tabs", line)
		}
		i, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, fmt.Errorf("list: %q: index: %w", line, err)
		}
		out = append(out, Candidate{Part: f[0], Index: i, Name: f[2], Footprint: f[3]})
	}
	return out, sc.Err()
}

var (
	benchLine = regexp.MustCompile(`^Benchmark\w+/(\S+)/c(\d+)-\d+\s`)
	metric    = regexp.MustCompile(`([\d.]+) (ns/value|cpu-ns/value|B/value)`)
	heapLine  = regexp.MustCompile(`^footprint (\S+) heap_bytes (\d+)$`)
	casesLine = regexp.MustCompile(`CASES\t([^\t]+)\t([^\t]+)\t(\d+/\d+)`)
)

// Go 1.27 testing rewrites spaces in sub-benchmark names to underscores (testing/match.go rewrite).
func benchName(part string) string { return strings.ReplaceAll(part, " ", "_") }

type round struct {
	samples map[string]map[string][]float64
	heap    map[string]float64
}

func parseRound(r io.Reader) (round, error) {
	rd := round{samples: map[string]map[string][]float64{}, heap: map[string]float64{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := benchLine.FindStringSubmatch(line); m != nil {
			k := m[1] + "/" + m[2]
			if rd.samples[k] == nil {
				rd.samples[k] = map[string][]float64{}
			}
			for _, mm := range metric.FindAllStringSubmatch(line, -1) {
				v, err := strconv.ParseFloat(mm[1], 64)
				if err != nil {
					return rd, err
				}
				rd.samples[k][mm[2]] = append(rd.samples[k][mm[2]], v)
			}
		} else if m := heapLine.FindStringSubmatch(line); m != nil {
			v, err := strconv.ParseFloat(m[2], 64)
			if err != nil {
				return rd, err
			}
			rd.heap[m[1]] = v
		}
	}
	return rd, sc.Err()
}

func median(vs []float64) int64 {
	s := slices.Clone(vs)
	slices.Sort(s)
	return int64(math.RoundToEven(s[len(s)/2]))
}

func summarise(cands []Candidate, rounds []round, cases map[[2]string]string) (map[[2]string]*Reading, error) {
	out := map[[2]string]*Reading{}
	for _, c := range cands {
		k := [2]string{c.Part, c.Name}
		rd := &Reading{Cases: cases[k]}
		for ri, r := range rounds {
			s := r.samples[benchName(c.Part)+"/"+strconv.Itoa(c.Index)]
			if s == nil || len(s["ns/value"]) == 0 || len(s["cpu-ns/value"]) == 0 || len(s["B/value"]) == 0 {
				return nil, fmt.Errorf("round %d has no ns/value, cpu-ns/value and B/value for %s %s", ri+1, c.Part, c.Name)
			}
			base, ok1 := r.heap["baseline"]
			h, ok2 := r.heap[c.Footprint]
			if !ok1 || !ok2 {
				return nil, fmt.Errorf("round %d lacks the footprint of baseline or %s", ri+1, c.Footprint)
			}
			rd.NS = append(rd.NS, median(s["ns/value"]))
			rd.CPU = append(rd.CPU, median(s["cpu-ns/value"]))
			rd.Alloc = append(rd.Alloc, median(s["B/value"]))
			rd.Mem = append(rd.Mem, int64(max(0, h-base)))
		}
		out[k] = rd
	}
	return out, nil
}

func parseCases(r io.Reader) (map[[2]string]string, error) {
	out := map[[2]string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		if m := casesLine.FindStringSubmatch(sc.Text()); m != nil {
			out[[2]string{m[1], m[2]}] = m[3]
		}
	}
	return out, sc.Err()
}

func readRounds(dir string) ([]round, error) {
	files, err := filepath.Glob(filepath.Join(dir, "round-*.txt"))
	if err != nil {
		return nil, err
	}
	if len(files) < 2 {
		return nil, fmt.Errorf("%s: %d rounds, at least two are needed", dir, len(files))
	}
	var rounds []round
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		r, err := parseRound(f)
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		rounds = append(rounds, r)
	}
	return rounds, nil
}
