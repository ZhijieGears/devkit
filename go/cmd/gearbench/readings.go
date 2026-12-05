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

	"github.com/ZhijieGears/devkit/go/candidates"
	"github.com/ZhijieGears/devkit/go/internal/benchlist"
)

type Candidate = benchlist.Candidate

type Reading struct {
	Cases               string
	NS, CPU, Alloc, Mem []int64
	Same                *candidates.Same
}

const own = candidates.OwnName

var (
	benchLine = regexp.MustCompile(`^Benchmark\w+/(\S+)/c(\d+)(?:on(\d+))?(?:-\d+)?\s`)
	loadLine  = regexp.MustCompile(`^load-(all|unit (\S+)) ns (\d+) cpu (\d+) heap_bytes (\d+)$`)
	metric    = regexp.MustCompile(`([\d.]+) (ns/value|cpu-ns/value|B/value)`)
	heapLine  = regexp.MustCompile(`^footprint (\S+) heap_bytes (\d+)$`)
	casesLine = regexp.MustCompile(`CASES\t([^\t]+)\t([^\t]+)\t(\d+/\d+)`)
)

// Go 1.27 testing rewrites spaces in sub-benchmark names to underscores (testing/match.go rewrite).
func benchName(part string) string { return strings.ReplaceAll(part, " ", "_") }

func sampleKey(part string, i, on int) string {
	k := benchName(part) + "/" + strconv.Itoa(i)
	if on >= 0 {
		k += "on" + strconv.Itoa(on)
	}
	return k
}

const allUnits = "\x00all"

type round struct {
	samples map[string]map[string][]float64
	heap    map[string]float64
	load    map[string]map[string][]float64
}

func parseRound(r io.Reader) (round, error) {
	rd := round{samples: map[string]map[string][]float64{}, heap: map[string]float64{}, load: map[string]map[string][]float64{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := loadLine.FindStringSubmatch(line); m != nil {
			unit := allUnits
			if m[2] != "" {
				unit = m[2]
			}
			if rd.load[unit] == nil {
				rd.load[unit] = map[string][]float64{}
			}
			for i, metric := range []string{"ns", "cpu", "mem"} {
				v, err := strconv.ParseFloat(m[3+i], 64)
				if err != nil {
					return rd, err
				}
				rd.load[unit][metric] = append(rd.load[unit][metric], v)
			}
		} else if m := benchLine.FindStringSubmatch(line); m != nil {
			k := m[1] + "/" + m[2]
			if m[3] != "" {
				k += "on" + m[3]
			}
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
	own := map[string]int{}
	for _, c := range cands {
		if c.Name == candidates.OwnName {
			own[c.Part] = c.Index
		}
	}
	out := map[[2]string]*Reading{}
	for _, c := range cands {
		k := [2]string{c.Part, c.Name}
		rd := &Reading{Cases: cases[k]}
		o, hasOwn := own[c.Part]
		same := hasOwn && c.Index != o && partlyPassed(rd.Cases)
		if same {
			rd.Same = &candidates.Same{}
		}
		for ri, r := range rounds {
			s, err := values(r, c.Part, c.Index, -1, ri)
			if err != nil {
				return nil, err
			}
			base, ok1 := r.heap["baseline"]
			h, ok2 := r.heap[c.Footprint]
			if !ok1 || !ok2 {
				return nil, fmt.Errorf("round %d lacks the footprint of baseline or %s", ri+1, c.Footprint)
			}
			rd.NS = append(rd.NS, s[0])
			rd.CPU = append(rd.CPU, s[1])
			rd.Alloc = append(rd.Alloc, s[2])
			rd.Mem = append(rd.Mem, int64(max(0, h-base)))
			if !same {
				continue
			}
			it, err := values(r, c.Part, c.Index, c.Index, ri)
			if err != nil {
				return nil, fmt.Errorf("%w: %s passes only %s, so bench/compare must also run it and the own implementation on the cases it passes (devkit bench.Part)", err, c.Name, rd.Cases)
			}
			mine, err := values(r, c.Part, o, c.Index, ri)
			if err != nil {
				return nil, fmt.Errorf("%w: %s passes only %s, so bench/compare must also run it and the own implementation on the cases it passes (devkit bench.Part)", err, c.Name, rd.Cases)
			}
			rd.Same.NS, rd.Same.CPU, rd.Same.Alloc = append(rd.Same.NS, it[0]), append(rd.Same.CPU, it[1]), append(rd.Same.Alloc, it[2])
			rd.Same.Own.NS, rd.Same.Own.CPU, rd.Same.Own.Alloc = append(rd.Same.Own.NS, mine[0]), append(rd.Same.Own.CPU, mine[1]), append(rd.Same.Own.Alloc, mine[2])
		}
		out[k] = rd
	}
	return out, nil
}

func partlyPassed(cases string) bool {
	var passed, total int
	_, err := fmt.Sscanf(cases, "%d/%d", &passed, &total)
	return err == nil && passed > 0 && passed < total
}

func values(r round, part string, i, on, ri int) ([3]int64, error) {
	s := r.samples[sampleKey(part, i, on)]
	if s == nil || len(s["ns/value"]) == 0 || len(s["cpu-ns/value"]) == 0 || len(s["B/value"]) == 0 {
		name := fmt.Sprintf("c%d", i)
		if on >= 0 {
			name += fmt.Sprintf("on%d", on)
		}
		return [3]int64{}, fmt.Errorf("round %d has no ns/value, cpu-ns/value and B/value for %s %s", ri+1, part, name)
	}
	return [3]int64{median(s["ns/value"]), median(s["cpu-ns/value"]), median(s["B/value"])}, nil
}

func summariseLoad(rounds []round) (*candidates.Load, error) {
	if len(rounds[0].load) == 0 {
		return nil, nil
	}
	var units []string
	for u := range rounds[0].load {
		if u != allUnits {
			units = append(units, u)
		}
	}
	slices.Sort(units)
	l := &candidates.Load{}
	for _, u := range units {
		l.Units = append(l.Units, candidates.UnitLoad{Unit: u})
	}
	for ri, r := range rounds {
		all := r.load[allUnits]
		if all == nil {
			return nil, fmt.Errorf("round %d has no load-all reading", ri+1)
		}
		l.All.NS = append(l.All.NS, median(all["ns"]))
		l.All.Mem = append(l.All.Mem, median(all["mem"]))
		for i, u := range units {
			s := r.load[u]
			if s == nil {
				return nil, fmt.Errorf("round %d has no load reading of unit %s", ri+1, u)
			}
			l.Units[i].NS = append(l.Units[i].NS, median(s["ns"]))
			l.Units[i].CPU = append(l.Units[i].CPU, median(s["cpu"]))
			l.Units[i].Mem = append(l.Units[i].Mem, median(s["mem"]))
		}
	}
	return l, nil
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
		f, err := os.Open(p) //nolint:gosec // reads the files of the repository it is run in, as designed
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
