package bench

import (
	"fmt"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func cpuTime() time.Duration {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

func safe(call func()) {
	defer func() { _ = recover() }()
	call()
}

// Candidate is one timed candidate of a part: Index is its index in the part as bench/list prints it, so leaving
// untimed candidates out does not move the others' names.
type Candidate struct {
	Index int
	Calls []func()
}

func Part(b *testing.B, cands []Candidate) {
	for _, r := range runs(cands) {
		b.Run(r.name, func(b *testing.B) { values(b, r.calls) })
	}
}

type run struct {
	name  string
	calls []func()
}

func runs(cands []Candidate) []run {
	out := make([]run, len(cands))
	for i, c := range cands {
		out[i] = run{fmt.Sprintf("c%d", c.Index), c.Calls}
	}
	return out
}

func values(b *testing.B, calls []func()) {
	for _, c := range calls {
		safe(c)
	}
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	cpu0, wall0 := cpuTime(), time.Now()
	n := 0
	for b.Loop() {
		for _, c := range calls {
			safe(c)
		}
		n += len(calls)
	}
	wall, cpu := time.Since(wall0), cpuTime()-cpu0
	runtime.ReadMemStats(&m1)
	b.ReportMetric(0, "ns/op")
	b.ReportMetric(float64(wall.Nanoseconds())/float64(n), "ns/value")
	b.ReportMetric(float64(cpu.Nanoseconds())/float64(n), "cpu-ns/value")
	b.ReportMetric(float64(m1.TotalAlloc-m0.TotalAlloc)/float64(n), "B/value")
	b.ReportMetric(float64(m1.Mallocs-m0.Mallocs)/float64(n), "allocs/value")
}

const (
	footprintBudget    = time.Second
	footprintMinPasses = 3
	footprintMaxPasses = 100
)

func footprintPasses(onePass time.Duration) int {
	if onePass <= 0 {
		return footprintMaxPasses
	}
	return int(min(max(int64(footprintBudget/onePass), footprintMinPasses), footprintMaxPasses))
}

func heap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func Footprint[C any](cases func() []C, run func(C)) {
	cs := cases()
	pass := func() {
		for _, c := range cs {
			safe(func() { run(c) })
		}
	}
	start := time.Now()
	pass()
	for range footprintPasses(time.Since(start)) - 1 {
		pass()
	}
	cs = nil
	fmt.Printf("heap_bytes %d\n", heap())
	runtime.KeepAlive(run)
}
