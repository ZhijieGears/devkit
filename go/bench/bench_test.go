package bench

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunsAreNamedByTheCandidatesIndex(t *testing.T) {
	var ran []string
	calls := func(name string) []func() {
		var out []func()
		for i := range 2 {
			out = append(out, func() { ran = append(ran, fmt.Sprint(name, i)) })
		}
		return out
	}
	got := map[string][]string{}
	var names []string
	for _, r := range runs([]Candidate{{Index: 0, Calls: calls("own")}, {Index: 2, Calls: calls("lib")}}) {
		ran = nil
		for _, c := range r.calls {
			c()
		}
		names = append(names, r.name)
		got[r.name] = ran
	}
	if !slices.Equal(names, []string{"c0", "c2"}) || !slices.Equal(got["c2"], []string{"lib0", "lib1"}) {
		t.Errorf("runs %v: %v (an untimed candidate left out keeps the others' indexes)", names, got)
	}
}

func TestLoadProgram(t *testing.T) {
	loaded := map[string]int{}
	var lazy []bool
	open := func(l bool) (Units, error) {
		lazy = append(lazy, l)
		u := fakeUnits{loaded}
		if !l {
			for _, n := range u.Names() {
				_ = u.Load(n)
			}
		}
		return u, nil
	}
	run := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := loadMain(args, open, &out, &errb)
		return code, out.String(), errb.String()
	}
	if code, out, _ := run("list"); code != 0 || out != "a\nb\n" {
		t.Errorf("list: %d %q", code, out)
	}
	line := regexp.MustCompile(`^load-unit b ns \d+ cpu \d+ heap_bytes [1-9]\d*\n$`)
	if code, out, _ := run("unit", "b"); code != 0 || !line.MatchString(out) || loaded["b"] != 1 || loaded["a"] != 0 {
		t.Errorf("unit b: %d %q %v", code, out, loaded)
	}
	if code, out, _ := run("all"); code != 0 || !strings.HasPrefix(out, "load-all ns ") || loaded["a"] != 1 {
		t.Errorf("all: %d %q %v", code, out, loaded)
	}
	if code, _, errs := run("unit", "missing"); code != 1 || !strings.Contains(errs, "no unit missing") {
		t.Errorf("a missing unit: %d %q", code, errs)
	}
	if code, _, _ := run(); code != 2 {
		t.Errorf("no arguments: %d", code)
	}
	if !slices.Equal(lazy, []bool{true, true, false, true}) {
		t.Errorf("open lazy: %v", lazy)
	}
}

var kept [][]byte

type fakeUnits struct{ loaded map[string]int }

func (fakeUnits) Names() []string { return []string{"a", "b"} }

func (f fakeUnits) Load(name string) error {
	if name != "a" && name != "b" {
		return errors.New("no unit " + name)
	}
	f.loaded[name]++
	kept = append(kept, make([]byte, 1<<20))
	return nil
}

func TestFootprintPasses(t *testing.T) {
	for _, tc := range []struct {
		onePass time.Duration
		want    int
	}{
		{0, 100},
		{time.Microsecond, 100},
		{10 * time.Millisecond, 100},
		{20 * time.Millisecond, 50},
		{100 * time.Millisecond, 10},
		{400 * time.Millisecond, 3},
		{2 * time.Second, 3},
	} {
		if got := footprintPasses(tc.onePass); got != tc.want {
			t.Errorf("footprintPasses(%v) = %d, want %d", tc.onePass, got, tc.want)
		}
	}
}

func TestLoadingNothingGrowsNothingInAFreshProcess(t *testing.T) {
	if os.Getenv("DEVKIT_FRESH_LOAD") == "1" {
		line, err := measureLoad(func() error { return nil })
		fmt.Printf("gcs before %d\n%s\n", gcsBefore, line)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLoadingNothingGrowsNothingInAFreshProcess$")
	cmd.Env = append(os.Environ(), "DEVKIT_FRESH_LOAD=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	m := regexp.MustCompile(`gcs before 0\n.* heap_bytes (\d+)\n`).FindStringSubmatch(string(out))
	if m == nil {
		t.Fatalf("no reading taken before the process's first collection: %s", out)
	}
	// A runtime thread is about 5.6 KB; the measuring itself leaves a few hundred bytes at most.
	if n, _ := strconv.Atoi(m[1]); n >= 1024 {
		t.Errorf("a load of nothing grew the heap by %d B: %s", n, out)
	}
}

var gcsBefore = func() uint32 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.NumGC
}()

func TestFootprintAddsWhatGrewOutsideTheGoHeap(t *testing.T) {
	outside := uint64(1000)
	cases := func() []int { outside += 500; return []int{1, 2} }
	run := func(int) { outside += 10 }
	plain := footprint(cases, run, nil)
	got := footprint(cases, run, func() uint64 { return outside })
	if got < plain+500 || got > plain+500+10*2*footprintMaxPasses+1<<16 {
		t.Errorf("with the C heap %d, without %d: want what grew outside since the start added", got, plain)
	}
}
