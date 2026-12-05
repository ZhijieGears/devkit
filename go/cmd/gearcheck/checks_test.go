package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/ZhijieGears/devkit/go/internal/machinelock"
)

func TestEveryStepRunsAfterAFailure(t *testing.T) {
	var c checks
	ran := 0
	c.run("a", func() error { ran++; return failure("a is wrong") })
	c.run("b", func() error { ran++; return nil })
	c.run("c", func() error { ran++; return errors.Join(failure("c1"), nil, failure("c2")) })
	if ran != 3 || !slices.Equal(c.failed, []string{"a", "c"}) {
		t.Errorf("ran %d steps, failed %v", ran, c.failed)
	}
}

func TestGivingUpOnTheLockHasItsOwnStatus(t *testing.T) {
	waited := fmt.Errorf("%w after 15m0s", machinelock.ErrWaited)
	if got := exitStatus(waited); got != 3 {
		t.Errorf("gave up waiting: status %d, want 3", got)
	}
	if got := exitStatus(errors.New("no go.mod in this repository")); got != 1 {
		t.Errorf("other error: status %d, want 1", got)
	}
}
