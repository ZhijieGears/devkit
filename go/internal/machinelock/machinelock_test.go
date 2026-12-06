package machinelock

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fast(t *testing.T) string {
	t.Helper()
	oldPoll, oldReport := poll, report
	poll, report = 5*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { poll, report = oldPoll, oldReport })
	return filepath.Join(t.TempDir(), "gearbench.lock")
}

func TestWaiterNamesTheHolderAndGivesUp(t *testing.T) {
	p := fast(t)
	unlock, err := take(p, true, "gearbench", "gearbench sum in /g", 0, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	var log bytes.Buffer
	start := time.Now()
	_, err = take(p, false, "gearcheck", "gearcheck in /h", 220*time.Millisecond, &log)
	if !errors.Is(err, ErrWaited) {
		t.Fatalf("got %v, want ErrWaited", err)
	}
	if d := time.Since(start); d < 220*time.Millisecond || d > 2*time.Second {
		t.Errorf("gave up after %s, want about 220ms", d)
	}
	holder := fmt.Sprintf("pid %d (gearbench sum in /g), since ", os.Getpid())
	if !strings.Contains(err.Error(), holder) {
		t.Errorf("error %q does not name the holder %q", err, holder)
	}
	reports := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(reports) < 3 || len(reports) > 6 {
		t.Errorf("%d reports in 220ms at one per 50ms, want 3 to 6:\n%s", len(reports), log.String())
	}
	for _, r := range reports {
		if !strings.HasPrefix(r, "gearcheck: waiting for the machine lock") || !strings.Contains(r, holder) {
			t.Errorf("report %q does not name the holder %q", r, holder)
		}
	}
}

func TestWaiterTakesTheLockOnceFree(t *testing.T) {
	p := fast(t)
	unlock, err := take(p, true, "gearbench", "gearbench sum in /g", 0, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		unlock()
	}()
	var log bytes.Buffer
	again, err := take(p, false, "gearcheck", "gearcheck in /h", 0, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer again()
	if !strings.Contains(log.String(), "gearbench sum in /g") {
		t.Errorf("no report of the holder: %q", log.String())
	}
	if b, err := os.ReadFile(p); err != nil || len(b) != 0 {
		t.Errorf("the record outlives its holder: %q, %v", b, err)
	}
}

func TestMeasurementWaitsForChecks(t *testing.T) {
	p := fast(t)
	deadMeasurement := exec.Command("true")
	if err := deadMeasurement.Run(); err != nil {
		t.Fatal(err)
	}
	record := fmt.Sprintf("%d\t%s\tgearbench old in /g\n", deadMeasurement.Process.Pid, time.Now().Format(time.RFC3339))
	if err := os.WriteFile(p, []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	unlock, err := take(p, false, "gearcheck", "gearcheck in /h", 0, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	var log bytes.Buffer
	_, err = take(p, true, "gearbench", "gearbench sum in /g", 30*time.Millisecond, &log)
	if !errors.Is(err, ErrWaited) {
		t.Fatalf("got %v, want ErrWaited", err)
	}
	if !strings.Contains(log.String(), "checks (gearcheck)") || strings.Contains(log.String(), "gearbench old") {
		t.Errorf("report %q should name the checks, not the dead measurement", log.String())
	}
}

func TestLockIsTheSameWhateverTMPDIRSays(t *testing.T) {
	p := fast(t)
	old := file
	file = p
	t.Cleanup(func() { file = old })
	unlock, err := take(p, true, "gearbench", "gearbench sum in /g", 0, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	t.Setenv("TMPDIR", t.TempDir())
	_, err = Take(true, "gearbench", "gearbench sum in /h", 30*time.Millisecond, io.Discard)
	if !errors.Is(err, ErrWaited) {
		t.Fatalf("got %v, want ErrWaited: a worktree with its own TMPDIR took a lock of its own", err)
	}
}
