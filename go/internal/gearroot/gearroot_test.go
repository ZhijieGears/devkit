package gearroot

import (
	"os"
	"path/filepath"
	"testing"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFindWalksUpToTheNearestMarker(t *testing.T) {
	top := t.TempDir()
	gear := filepath.Join(top, "gear")
	touch(t, filepath.Join(gear, ".git"))
	touch(t, filepath.Join(gear, "gear.yaml"))
	deep := filepath.Join(gear, "bench", "compare")
	if err := os.MkdirAll(deep, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, start := range []string{gear, filepath.Join(gear, "bench"), deep} {
		got, err := Find(start, "gear.yaml")
		if err != nil || got != gear {
			t.Errorf("Find(%s) = %q, %v; want %s", start, got, err, gear)
		}
	}
}

func TestFindTakesAnyOfTheMarkers(t *testing.T) {
	lib := t.TempDir()
	touch(t, filepath.Join(lib, ".git"))
	sub := filepath.Join(lib, "go", "cmd")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	got, err := Find(sub, "gear.yaml", ".git")
	if err != nil || got != lib {
		t.Errorf("Find = %q, %v; want %s", got, err, lib)
	}
}

func TestFindNamesTheMarkersWhenNoneIsAbove(t *testing.T) {
	_, err := Find(t.TempDir(), "gear.yaml")
	if err == nil || err.Error() != "no gear.yaml in this directory or any above it" {
		t.Errorf("err = %v", err)
	}
}
