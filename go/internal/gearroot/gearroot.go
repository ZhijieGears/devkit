package gearroot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func Find(start string, markers ...string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
				return dir, nil
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", errors.New("no " + strings.Join(markers, " or ") + " in this directory or any above it")
		}
		dir = up
	}
}

func Enter(markers ...string) error {
	root, err := Find(".", markers...)
	if err != nil {
		return err
	}
	return os.Chdir(root)
}
