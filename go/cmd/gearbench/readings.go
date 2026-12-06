package main

import (
	"bufio"
	"errors"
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
	benchLine     = regexp.MustCompile(`^Benchmark\w+/(\S+)/c(\d+)(?:on(\d+))?(?:-\d+)?\s`)
	loadLine      = regexp.MustCompile(`^load-(all|unit (\S+)) ns (\d+) cpu (\d+) heap_bytes (\d+)$`)
	metric        = regexp.MustCompile(`([\d.]+) (ns/value|cpu-ns/value|B/value)`)
	heapLine      = regexp.MustCompile(`^footprint (\S+) heap_bytes (\d+)$`)
	casesLine     = regexp.MustCompile(`CASES\t([^\t]+)\t([^\t]+)\t(\d+/\d+)`)
	nativeReading = regexp.MustCompile(`^(value [\d.]+ [\d.]+ -?[\d.]+|mem -?\d+|cases \d+/\d+)$`)
	nativeLine    = regexp.MustCompile(`^native\t([^\t]+)\t([^\t]+)\t(?:value ([\d.]+) ([\d.]+) (-?[\d.]+)|mem (-?\d+)|cases (\d+/\d+))$`)
)

func nativeKey(part, name string) string { return part + "\t" + name }

type nativeRound struct {
	ns, cpu, alloc []float64
	mem            []float64
	cases          string
}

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
	heaps   map[string][]float64
	load    map[string]map[string][]float64
	native  map[string]*nativeRound
}

func parseRound(r io.Reader) (round, error) {
	rd := round{samples: map[string]map[string][]float64{}, heap: map[string]float64{}, heaps: map[string][]float64{}, load: map[string]map[string][]float64{}, native: map[string]*nativeRound{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := nativeLine.FindStringSubmatch(line); m != nil {
			if err := rd.addNative(m); err != nil {
				return rd, err
			}
		} else if m := loadLine.FindStringSubmatch(line); m != nil {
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
			rd.heaps[m[1]] = append(rd.heaps[m[1]], v)
		}
	}
	return rd, sc.Err()
}

func (rd round) addNative(m []string) error {
	k := nativeKey(m[1], m[2])
	n := rd.native[k]
	if n == nil {
		n = &nativeRound{}
		rd.native[k] = n
	}
	switch {
	case m[7] != "":
		n.cases = m[7]
	case m[6] != "":
		v, err := strconv.ParseFloat(m[6], 64)
		if err != nil {
			return err
		}
		n.mem = append(n.mem, v)
	default:
		var vs [3]float64
		for i := range vs {
			v, err := strconv.ParseFloat(m[3+i], 64)
			if err != nil {
				return err
			}
			vs[i] = v
		}
		n.ns, n.cpu, n.alloc = append(n.ns, vs[0]), append(n.cpu, vs[1]), append(n.alloc, vs[2])
	}
	return nil
}

func summariseNative(natives []benchlist.Native, rounds []round) (map[[2]string]*Reading, []string, error) {
	out := map[[2]string]*Reading{}
	var warnings []string
	for _, n := range natives {
		k := nativeKey(n.Part, n.Candidate)
		rd := &Reading{}
		var lowAlloc int64
		for ri, r := range rounds {
			s := r.native[k]
			if s == nil || len(s.ns) == 0 {
				return nil, nil, fmt.Errorf("round %d has no value line from the native command of %s / %s", ri+1, n.Part, n.Candidate)
			}
			if ri == 0 {
				if len(s.mem) == 0 || s.cases == "" {
					return nil, nil, fmt.Errorf("round 1 lacks the mem or cases line from the native command of %s / %s", n.Part, n.Candidate)
				}
				mem := median(s.mem)
				if mem < 0 {
					warnings = append(warnings, fmt.Sprintf("%s / %s: %s: written as 0, check the native command", n.Part, n.Candidate, nativeBelow("mem", mem, "B")))
				}
				rd.Mem, rd.Cases = []int64{max(0, mem)}, s.cases
			} else if s.cases != "" && s.cases != rd.Cases {
				return nil, nil, fmt.Errorf("the native command of %s / %s passes %s in round 1 and %s in round %d", n.Part, n.Candidate, rd.Cases, s.cases, ri+1)
			}
			alloc := median(s.alloc)
			if alloc < 0 && lowAlloc == 0 {
				lowAlloc = alloc
			}
			rd.NS, rd.CPU, rd.Alloc = append(rd.NS, median(s.ns)), append(rd.CPU, median(s.cpu)), append(rd.Alloc, max(0, alloc))
		}
		if lowAlloc < 0 {
			warnings = append(warnings, fmt.Sprintf("%s / %s: %s: written as 0, check the native command", n.Part, n.Candidate, nativeBelow("alloc", lowAlloc, "B/value")))
		}
		out[[2]string{n.Part, n.Candidate}] = rd
	}
	return out, warnings, nil
}

func nativeBelow(what string, v int64, unit string) string {
	return fmt.Sprintf("native %s %d %s is below its baseline", what, v, unit)
}

func footprintBelow(program string, h, base float64) string {
	return fmt.Sprintf("footprint %s %d B is below baseline %d B", program, int64(h), int64(base))
}

func median(vs []float64) int64 {
	s := slices.Clone(vs)
	slices.Sort(s)
	return int64(math.RoundToEven(s[len(s)/2]))
}

func summarise(cands []Candidate, rounds []round, cases map[[2]string]string) (map[[2]string]*Reading, []string, error) {
	var warnings []string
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
		if c.Footprint == "" {
			out[k] = rd
			continue
		}
		base, ok1 := rounds[0].heap["baseline"]
		h, ok2 := rounds[0].heap[c.Footprint]
		if !ok1 || !ok2 {
			return nil, nil, fmt.Errorf("round 1 lacks the footprint of baseline or %s", c.Footprint)
		}
		if h < base {
			warnings = append(warnings, fmt.Sprintf("%s / %s: %s: written as 0 (gearbench -check tells run-to-run noise from wrong footprint programs)", c.Part, c.Name, footprintBelow(c.Footprint, h, base)))
		}
		rd.Mem = []int64{int64(max(0, h-base))}
		o, hasOwn := own[c.Part]
		if hasOwn && c.Index != o && partlyPassed(rd.Cases) && rounds[0].samples[sampleKey(c.Part, c.Index, c.Index)] != nil {
			rd.Same = &candidates.Same{}
		}
		for ri, r := range rounds {
			s, err := values(r, c.Part, c.Index, -1, ri)
			if err != nil {
				return nil, nil, err
			}
			rd.NS = append(rd.NS, s[0])
			rd.CPU = append(rd.CPU, s[1])
			rd.Alloc = append(rd.Alloc, s[2])
			if rd.Same == nil {
				continue
			}
			it, err := values(r, c.Part, c.Index, c.Index, ri)
			if err != nil {
				return nil, nil, err
			}
			mine, err := values(r, c.Part, o, c.Index, ri)
			if err != nil {
				return nil, nil, fmt.Errorf("%w: bench.Part runs %s and the own implementation on the cases %s passes together", err, c.Name, c.Name)
			}
			rd.Same.NS, rd.Same.CPU, rd.Same.Alloc = append(rd.Same.NS, it[0]), append(rd.Same.CPU, it[1]), append(rd.Same.Alloc, it[2])
			rd.Same.Own.NS, rd.Same.Own.CPU, rd.Same.Own.Alloc = append(rd.Same.Own.NS, mine[0]), append(rd.Same.Own.CPU, mine[1]), append(rd.Same.Own.Alloc, mine[2])
		}
		out[k] = rd
	}
	return out, warnings, nil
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

// summariseLoad takes the load readings of the first round: they are measured in one round (launchpad
// docs/platform/gears.md section 2.3).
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
	r := rounds[0]
	all := r.load[allUnits]
	if all == nil {
		return nil, errors.New("round 1 has no load-all reading")
	}
	l.All.NS = []int64{median(all["ns"])}
	l.All.Mem = []int64{median(all["mem"])}
	for i, u := range units {
		s := r.load[u]
		if s == nil {
			return nil, fmt.Errorf("round 1 has no load reading of unit %s", u)
		}
		l.Units[i].NS = []int64{median(s["ns"])}
		l.Units[i].CPU = []int64{median(s["cpu"])}
		l.Units[i].Mem = []int64{median(s["mem"])}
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
