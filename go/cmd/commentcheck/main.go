package main

import (
	"fmt"
	"os"

	"github.com/ZhijieGears/devkit/go/internal/comments"
)

func main() {
	roots := os.Args[1:]
	if len(roots) == 0 {
		roots = []string{"."}
	}
	bad, err := comments.Check(roots, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if bad > 0 {
		os.Exit(1)
	}
}
