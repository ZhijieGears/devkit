package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ZhijieGears/devkit/go/internal/benchlist"
	"github.com/ZhijieGears/devkit/go/internal/machinelock"
)

func main() {
	rounds := flag.Int("rounds", 2, "rounds to run")
	count := flag.Int("count", 5, "runs of each candidate in a round (go test -count); the round keeps the median")
	write := flag.String("write", "", "write the readings of an earlier run directory (bench/results/<run>) instead of measuring")
	quiet := flag.Float64("quiet", 0.5, "most CPU cores other programs may use, before and during a round; a busier round is run again")
	name := flag.String("name", "", "the run directory's name under bench/results (default <date>-<commit>)")
	load := flag.Bool("load", false, "also measure the load readings of the Gear's own implementation (bench/load)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage, in a Gear's clone or worktree: gearbench [-rounds 2] [-count 5] [-name run] [-load] <part>...\n       gearbench -write bench/results/<run> [<part>...]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if err := run(*rounds, *count, *write, *name, *quiet, *load, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "gearbench:", err)
		os.Exit(1)
	}
}

func run(rounds, count int, write, name string, quiet float64, load bool, parts []string) error {
	if _, err := os.Stat("candidates.yaml"); err != nil {
		return errors.New("run it in the root of a Gear's clone or worktree (no candidates.yaml here)")
	}
	var cands []Candidate
	if len(parts) > 0 || write != "" {
		var err error
		if cands, err = listCandidates(parts); err != nil {
			return err
		}
	}
	dir := write
	if dir == "" {
		if len(parts) == 0 && !load {
			return errors.New("name the parts to measure, or -load: only the parts being compared are measured")
		}
		if rounds < 2 {
			return errors.New("at least two rounds")
		}
		var err error
		if dir, err = measure(cands, parts, load, rounds, count, name, quiet); err != nil {
			return err
		}
	}
	rs, err := readRounds(dir)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		cands = slices.DeleteFunc(cands, func(c Candidate) bool {
			return rs[0].samples[sampleKey(c.Part, c.Index, -1)] == nil
		})
	}
	doc, err := os.ReadFile("candidates.yaml")
	if err != nil {
		return err
	}
	var readings map[[2]string]*Reading
	if len(cands) > 0 {
		cases, err := correctness(parts)
		if err != nil {
			return err
		}
		if readings, err = summarise(cands, rs, cases); err != nil {
			return err
		}
		if doc, err = setReadings(doc, readings); err != nil {
			return err
		}
	}
	loaded, err := summariseLoad(rs)
	if err != nil {
		return err
	}
	if loaded != nil {
		if doc, err = setLoad(doc, loaded); err != nil {
			return err
		}
	}
	if readings == nil && loaded == nil {
		return fmt.Errorf("%s has no readings", dir)
	}
	if err := os.WriteFile("candidates.yaml", doc, 0o600); err != nil { //nolint:gosec // writes candidates.yaml of the repository it is run in, as designed
		return err
	}
	fmt.Printf("readings of %s written to candidates.yaml:\n", dir)
	for _, c := range cands {
		r := readings[[2]string{c.Part, c.Name}]
		fmt.Printf("  %s / %s: cases %s ns %v cpu %v alloc %v mem %v\n", c.Part, c.Name, r.Cases, r.NS, r.CPU, r.Alloc, r.Mem)
		if r.Same != nil {
			fmt.Printf("    on the cases it passes: ns %v cpu %v alloc %v; own ns %v cpu %v alloc %v\n",
				r.Same.NS, r.Same.CPU, r.Same.Alloc, r.Same.Own.NS, r.Same.Own.CPU, r.Same.Own.Alloc)
		}
	}
	if loaded != nil {
		fmt.Printf("  load, all units at startup: ns %v mem %v\n", loaded.All.NS, loaded.All.Mem)
		for _, u := range loaded.Units {
			fmt.Printf("  load, %s alone: ns %v cpu %v mem %v\n", u.Unit, u.NS, u.CPU, u.Mem)
		}
	}
	return nil
}

func measureLoad(w io.Writer, bin string, units []string, count int) error {
	runs := [][]string{{"all"}}
	for _, u := range units {
		runs = append(runs, []string{"unit", u})
	}
	for _, args := range runs {
		for range count {
			cmd := exec.Command(bin, args...) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
			cmd.Dir, cmd.Stderr = "bench", os.Stderr
			out, err := cmd.Output()
			if err != nil {
				return fmt.Errorf("bench/load %s: %w", strings.Join(args, " "), err)
			}
			if _, err := w.Write(out); err != nil {
				return err
			}
		}
	}
	return nil
}

func goIn(dir string, env []string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	return cmd
}

func partsEnv(parts []string) []string { return []string{"PARTS=" + strings.Join(parts, "\n")} }

func listCandidates(parts []string) ([]Candidate, error) {
	cands, missing, err := benchlist.Check(".", parts)
	if err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, errors.New("bench/list printed no candidates")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("candidates.yaml lacks what bench/list prints; add the entries (name, project, version, lang, license) before measuring:\n  %s", strings.Join(missing, "\n  "))
	}
	return cands, nil
}

func correctness(parts []string) (map[[2]string]string, error) {
	cmd := goIn("bench", partsEnv(parts), "test", "./compare", "-run", "Correctness", "-count=1", "-v")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("the correctness test in bench/compare failed: %w", err)
	}
	return parseCases(bytes.NewReader(out))
}

func powerProfile() string {
	out, err := exec.Command("powerprofilesctl", "get").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func setPower(p string) {
	if p != "" {
		if err := exec.Command("powerprofilesctl", "set", p).Run(); err != nil { //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
			fmt.Fprintln(os.Stderr, "gearbench: powerprofilesctl set", p+":", err)
		}
	}
}

func measure(cands []Candidate, parts []string, load bool, rounds, count int, name string, quiet float64) (string, error) {
	unlock, err := machinelock.Take(true, "gearbench: a measurement or a check is running; waiting for it", os.Stderr)
	if err != nil {
		return "", err
	}
	defer unlock()
	prev := powerProfile()
	if prev != "" {
		setPower("performance")
		defer setPower(prev)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		go func() {
			s := <-sig
			setPower(prev)
			fmt.Fprintf(os.Stderr, "gearbench: stopped by %v; power profile back to %s\n", s, prev)
			os.Exit(1)
		}()
	}
	commit, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "", err
	}
	if name == "" {
		name = time.Now().UTC().Format("2006-01-02") + "-" + strings.TrimSpace(string(commit))
	}
	dir := filepath.Join("bench", "results", name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	bin, err := os.MkdirTemp("", "gearbench")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(bin) }()
	var programs []string
	if len(parts) > 0 {
		programs = []string{"baseline"}
	}
	for _, c := range cands {
		if !slices.Contains(programs, c.Footprint) {
			programs = append(programs, c.Footprint)
		}
	}
	for _, p := range programs {
		if err := goIn("bench", nil, "build", "-o", filepath.Join(bin, p), "./footprint/"+p).Run(); err != nil {
			return "", fmt.Errorf("build footprint/%s: %w", p, err)
		}
	}
	var units []string
	if load {
		if err := goIn("bench", nil, "build", "-o", filepath.Join(bin, "load"), "./load").Run(); err != nil {
			return "", fmt.Errorf("build bench/load: %w", err)
		}
		list := exec.Command(filepath.Join(bin, "load"), "list") //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
		list.Dir, list.Stderr = "bench", os.Stderr
		out, err := list.Output()
		if err != nil {
			return "", fmt.Errorf("bench/load list: %w", err)
		}
		units = strings.Fields(string(out))
	}
	version, _ := exec.Command("go", "version").Output()
	cpu := ""
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "model name") {
				cpu = strings.TrimSpace(strings.SplitN(l, ":", 2)[1])
				break
			}
		}
	}
	kernel, _ := exec.Command("uname", "-r").Output()
	for r := 1; r <= rounds; r++ {
		if err := waitQuiet(quiet); err != nil {
			return "", err
		}
		start, err := sample()
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, fmt.Sprintf("round-%d.txt", r))
		f, err := os.Create(path) //nolint:gosec // reads the files of the repository it is run in, as designed
		if err != nil {
			return "", err
		}
		w := io.MultiWriter(f, os.Stdout)
		header := fmt.Sprintf("# power profile: %s (was %s)\n# %s; %s; %s\n# commit %s; %s\n# parts: %s; load: %v; round %d of %d\n",
			powerProfile(), prev, strings.TrimSpace(string(version)), cpu, strings.TrimSpace(string(kernel)),
			strings.TrimSpace(string(commit)), time.Now().UTC().Format(time.RFC3339), strings.Join(parts, ", "), load, r, rounds)
		if _, err := io.WriteString(w, header); err != nil {
			_ = f.Close()
			return "", err
		}
		if len(parts) > 0 {
			cmd := goIn("bench", partsEnv(parts), "test", "./compare", "-run", "^$", "-bench", ".", "-count", fmt.Sprint(count))
			cmd.Stdout = w
			if err := cmd.Run(); err != nil {
				_ = f.Close()
				return "", fmt.Errorf("round %d: %w", r, err)
			}
		}
		footprints := programs
		if r > 1 {
			footprints = nil
		}
		for _, p := range footprints {
			fp := exec.Command(filepath.Join(bin, p)) //nolint:gosec // runs the Go toolchain and the programs of the repository it is run in, as designed
			fp.Dir = "bench"
			fp.Stderr = os.Stderr
			out, err := fp.Output()
			if err != nil {
				_ = f.Close()
				return "", fmt.Errorf("round %d: footprint %s: %w", r, p, err)
			}
			if _, err := fmt.Fprintf(w, "footprint %s %s\n", p, strings.TrimSpace(string(out))); err != nil {
				_ = f.Close()
				return "", err
			}
		}
		if load {
			if err := measureLoad(w, filepath.Join(bin, "load"), units, count); err != nil {
				_ = f.Close()
				return "", fmt.Errorf("round %d: %w", r, err)
			}
		}
		end, err := sample()
		if err != nil {
			_ = f.Close()
			return "", err
		}
		used := othersCores(start, end, runtime.NumCPU())
		if _, err := fmt.Fprintf(w, "# other programs used %.2f cores during the round (limit %.2f)\n", used, quiet); err != nil {
			_ = f.Close()
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", err
		}
		if used > quiet {
			fmt.Fprintf(os.Stderr, "gearbench: round %d discarded: other programs used %.2f cores; running it again\n", r, used)
			r--
		}
	}
	return dir, nil
}
