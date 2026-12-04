package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type cpuSample struct {
	busy, total uint64
	children    time.Duration
	at          time.Time
}

func parseStat(line string) (busy, total uint64, err error) {
	f := strings.Fields(line)
	if len(f) < 8 || f[0] != "cpu" {
		return 0, 0, fmt.Errorf("/proc/stat: unexpected first line %q", line)
	}
	for i, s := range f[1:] {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0, err
		}
		total += v
		if i != 3 && i != 4 {
			busy += v
		}
	}
	return busy, total, nil
}

func sample() (cpuSample, error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuSample{}, err
	}
	line, _, _ := strings.Cut(string(b), "\n")
	busy, total, err := parseStat(line)
	if err != nil {
		return cpuSample{}, err
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &ru); err != nil {
		return cpuSample{}, err
	}
	children := time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	return cpuSample{busy: busy, total: total, children: children, at: time.Now()}, nil
}

func othersCores(a, b cpuSample, cores int) float64 {
	if b.total <= a.total || !b.at.After(a.at) {
		return 0
	}
	all := float64(b.busy-a.busy) / float64(b.total-a.total) * float64(cores)
	ours := (b.children - a.children).Seconds() / b.at.Sub(a.at).Seconds()
	return max(0, all-ours)
}

func busiest() string {
	out, err := exec.Command("ps", "-eo", "pcpu,comm", "--sort=-pcpu").Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 6 {
		lines = lines[:6]
	}
	return strings.Join(lines, "\n")
}

func waitQuiet(limit float64) error {
	last := time.Time{}
	for {
		a, err := sample()
		if err != nil {
			return err
		}
		time.Sleep(5 * time.Second)
		b, err := sample()
		if err != nil {
			return err
		}
		used := othersCores(a, b, runtime.NumCPU())
		if used <= limit {
			return nil
		}
		if time.Since(last) >= time.Minute {
			fmt.Fprintf(os.Stderr, "gearbench: other programs use %.2f cores (limit %.2f); waiting for the machine to be quiet. Busiest:\n%s\n", used, limit, busiest())
			last = time.Now()
		}
	}
}
