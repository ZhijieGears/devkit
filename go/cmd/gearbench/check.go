package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ZhijieGears/devkit/go/internal/benchlist"
)

// A footprint program's heap reading varies from run to run: fuzzymatch's baseline gave 510872 to 516608 B in five
// runs (devkit go/v0.12.7, Go 1.27.4), so -check runs each three times and allows the spread.
const checkFootprintRuns = 3

func check(parts []string) error {
	if len(parts) == 0 {
		return errors.New("-check: name the parts to check")
	}
	listed, err := listCandidates(parts)
	if err != nil {
		return err
	}
	cands, natives := listed.Go, listed.Native
	if err := needTimed(cands, natives); err != nil {
		return err
	}
	doc, err := os.ReadFile("candidates.yaml")
	if err != nil {
		return err
	}
	if err := writable(doc, cands, natives); err != nil {
		return err
	}
	var out bytes.Buffer
	cases := map[[2]string]string{}
	if len(cands) > 0 {
		cmd := goIn("bench", partsEnv(goParts(cands)), "test", "./compare", "-run", "Correctness", "-bench", ".", "-benchtime", "1x", "-count", "1", "-v")
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("bench/compare (correctness test and one pass of each benchmark): %w\n%s", err, out.String())
		}
		if cases, err = parseCases(bytes.NewReader(out.Bytes())); err != nil {
			return err
		}
		bin, err := os.MkdirTemp("", "gearbench-check")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(bin) }()
		programs, err := buildFootprints(bin, cands)
		if err != nil {
			return err
		}
		for range checkFootprintRuns {
			for _, p := range programs {
				if err := runFootprint(&out, bin, p); err != nil {
					return err
				}
			}
		}
	}
	for _, n := range natives {
		if err := runNative(&out, n, 1, true); err != nil {
			return err
		}
	}
	rd, err := parseRound(bytes.NewReader(out.Bytes()))
	if err != nil {
		return err
	}
	report, problems := judgeCheck(cands, natives, rd, cases)
	for _, r := range report {
		fmt.Println(r)
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d problems:\n  %s", len(problems), strings.Join(problems, "\n  "))
	}
	fmt.Println("ready to measure")
	return nil
}

func judgeCheck(cands []Candidate, natives []benchlist.Native, rd round, cases map[[2]string]string) (report, problems []string) {
	base, baseSpread := medianSpread(rd.heaps["baseline"])
	for _, c := range cands {
		name := c.Part + " / " + c.Name
		cs, ok := cases[[2]string{c.Part, c.Name}]
		if !ok {
			problems = append(problems, name+": no CASES line from the correctness test")
		}
		ran := rd.samples[sampleKey(c.Part, c.Index, -1)] != nil
		if c.Footprint == "" {
			report = append(report, fmt.Sprintf("%s: cases %s, not timed (no footprint program)", name, cs))
			if ran {
				problems = append(problems, fmt.Sprintf("%s: not timed (no footprint program) but the benchmark ran c%d: leave it out of bench.Part", name, c.Index))
			}
			continue
		}
		if !ran {
			problems = append(problems, fmt.Sprintf("%s: the benchmark did not run c%d", name, c.Index))
		}
		h, spread := medianSpread(rd.heaps[c.Footprint])
		spread = max(spread, baseSpread)
		switch {
		case len(rd.heaps[c.Footprint]) == 0 || len(rd.heaps["baseline"]) == 0:
			problems = append(problems, fmt.Sprintf("%s: no footprint reading of baseline and %s", name, c.Footprint))
		case h < base-spread:
			report = append(report, fmt.Sprintf("%s: cases %s, footprint %s %d B, baseline %d B (spread %d B)", name, cs, c.Footprint, h, base, spread))
			problems = append(problems, fmt.Sprintf("%s: %s by more than the run-to-run spread (%d B): the footprint programs are wrong (a baseline must not be heavier than a candidate)", name, footprintBelow(c.Footprint, float64(h), float64(base)), spread))
		case h < base:
			report = append(report, fmt.Sprintf("%s: cases %s, footprint +0 B (%d B below the baseline, within its run-to-run spread of %d B)", name, cs, base-h, spread))
		default:
			report = append(report, fmt.Sprintf("%s: cases %s, footprint +%d B", name, cs, h-base))
		}
	}
	for _, n := range natives {
		name := n.Part + " / " + n.Candidate
		s := rd.native[nativeKey(n.Part, n.Candidate)]
		if s == nil || len(s.ns) == 0 || len(s.mem) == 0 || s.cases == "" {
			problems = append(problems, name+": the native command printed no value, mem or cases line")
			continue
		}
		mem, alloc := median(s.mem), median(s.alloc)
		report = append(report, fmt.Sprintf("%s: cases %s, mem %d B, alloc %d B/value", name, s.cases, mem, alloc))
		if mem < 0 {
			problems = append(problems, fmt.Sprintf("%s: %s: the native command is wrong", name, nativeBelow("mem", mem, "B")))
		}
		if alloc < 0 {
			problems = append(problems, fmt.Sprintf("%s: %s: the native command is wrong", name, nativeBelow("alloc", alloc, "B/value")))
		}
	}
	return report, problems
}

func medianSpread(vs []float64) (int64, int64) {
	if len(vs) == 0 {
		return 0, 0
	}
	return median(vs), int64(slices.Max(vs) - slices.Min(vs))
}

// needTimed refuses parts with no candidate to time: a Go candidate that bench/list gives no footprint program is not
// timed (it failed fit, launchpad docs/platform/gears.md section 2.3) and takes only its cases, and a part decided by fit
// takes only load readings.
func needTimed(cands []Candidate, natives []benchlist.Native) error {
	timed := map[string]bool{}
	for _, n := range natives {
		timed[n.Part] = true
	}
	for _, c := range cands {
		timed[c.Part] = timed[c.Part] || c.Footprint != ""
	}
	var none []string
	for _, p := range goParts(cands) {
		if !timed[p] {
			none = append(none, p)
		}
	}
	if len(none) > 0 {
		return fmt.Errorf("no candidate to time in these parts (none has a footprint program in bench/list or a line in bench/native.yaml): %s; a part decided by fit is not timed and takes only load readings (gearbench -load)", strings.Join(none, ", "))
	}
	return nil
}

func buildFootprints(bin string, cands []Candidate) ([]string, error) {
	programs := []string{"baseline"}
	for _, c := range cands {
		if c.Footprint != "" && !slices.Contains(programs, c.Footprint) {
			programs = append(programs, c.Footprint)
		}
	}
	for _, p := range programs {
		if err := goIn("bench", nil, "build", "-o", filepath.Join(bin, p), "./footprint/"+p).Run(); err != nil {
			return nil, fmt.Errorf("build footprint/%s: %w", p, err)
		}
	}
	return programs, nil
}

func runFootprint(w io.Writer, bin, p string) error {
	fp := exec.Command(filepath.Join(bin, p)) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
	fp.Dir = "bench"
	fp.Stderr = os.Stderr
	out, err := fp.Output()
	if err != nil {
		return fmt.Errorf("footprint %s: %w", p, err)
	}
	_, err = fmt.Fprintf(w, "footprint %s %s\n", p, strings.TrimSpace(string(out)))
	return err
}
