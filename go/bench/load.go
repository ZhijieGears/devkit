package bench

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"time"
)

// Units are a Gear's load units (launchpad docs/platform/performance.md section 2); gearkit's *Units is one.
type Units interface {
	Names() []string
	Load(name string) error
}

func Load(open func(lazy bool) (Units, error)) {
	os.Exit(loadMain(os.Args[1:], open, os.Stdout, os.Stderr))
}

func loadMain(args []string, open func(lazy bool) (Units, error), stdout, stderr io.Writer) int {
	fail := func(err error) int {
		_, _ = fmt.Fprintln(stderr, "load:", err)
		return 1
	}
	switch {
	case len(args) == 1 && args[0] == "list":
		u, err := open(true)
		if err != nil {
			return fail(err)
		}
		for _, n := range u.Names() {
			_, _ = fmt.Fprintln(stdout, n)
		}
	case len(args) == 2 && args[0] == "unit":
		u, err := open(true)
		if err != nil {
			return fail(err)
		}
		r, err := measureLoad(func() error { return u.Load(args[1]) })
		if err != nil {
			return fail(fmt.Errorf("unit %s: %w", args[1], err))
		}
		_, _ = fmt.Fprintf(stdout, "load-unit %s %s\n", args[1], r)
		runtime.KeepAlive(u)
	case len(args) == 1 && args[0] == "all":
		var u Units
		r, err := measureLoad(func() (err error) { u, err = open(false); return err })
		if err != nil {
			return fail(err)
		}
		_, _ = fmt.Fprintf(stdout, "load-all %s\n", r)
		runtime.KeepAlive(u)
	default:
		_, _ = fmt.Fprintln(stderr, "usage: load list | load unit <name> | load all")
		return 2
	}
	return 0
}

// measureLoad first gives the runtime the threads it will use: each new thread is about 5.6 KB of heap (quantity
// measured 11 KB on a load of nothing, devkit go/v0.13.4), started on demand by the first collections and the first
// busy moments, which a cheap load would otherwise be charged with. A collection on every processor at once while
// all of them are busy makes them all.
func measureLoad(load func() error) (string, error) {
	warmThreads()
	h0 := heap()
	cpu0, wall0 := cpuTime(), time.Now()
	err := load()
	wall, cpu := time.Since(wall0), cpuTime()-cpu0
	h1 := heap()
	if err != nil {
		return "", err
	}
	var grown uint64
	if h1 > h0 {
		grown = h1 - h0
	}
	return fmt.Sprintf("ns %d cpu %d heap_bytes %d", wall.Nanoseconds(), cpu.Nanoseconds(), grown), nil
}

func warmThreads() {
	var wg sync.WaitGroup
	stop := time.Now().Add(20 * time.Millisecond)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for time.Now().Before(stop) {
				runtime.Gosched()
			}
		})
	}
	runtime.GC()
	wg.Wait()
	runtime.GC()
}
