package main

import (
	"errors"
	"slices"
	"testing"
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
