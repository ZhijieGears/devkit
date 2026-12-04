package main

import (
	"math"
	"testing"
	"time"
)

func TestParseStat(t *testing.T) {
	busy, total, err := parseStat("cpu  100 5 50 1000 20 3 2 0 0 0")
	if err != nil || busy != 160 || total != 1180 {
		t.Errorf("busy %d total %d err %v", busy, total, err)
	}
	if _, _, err := parseStat("intr 1 2 3"); err == nil {
		t.Error("a line that is not the cpu total was accepted")
	}
}

func TestOthersCoresLeavesOutOurOwnChildren(t *testing.T) {
	t0 := time.Unix(0, 0)
	a := cpuSample{busy: 0, total: 0, at: t0}
	b := cpuSample{busy: 300, total: 1200, children: 2 * time.Second, at: t0.Add(10 * time.Second)}
	if got := othersCores(a, b, 12); math.Abs(got-2.8) > 1e-9 {
		t.Errorf("others = %v, want 2.8 (3 cores busy, 0.2 of them ours)", got)
	}
	b.children = 40 * time.Second
	if got := othersCores(a, b, 12); got != 0 {
		t.Errorf("others = %v, want 0 when our children account for all", got)
	}
}
