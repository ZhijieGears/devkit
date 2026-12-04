package machinelock

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func path() string { return filepath.Join(os.TempDir(), "gearbench.lock") }

func Take(exclusive bool, waiting string, log io.Writer) (func(), error) {
	f, err := os.OpenFile(path(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		if _, err := fmt.Fprintln(log, waiting); err != nil {
			_ = f.Close()
			return nil, err
		}
		if err := syscall.Flock(int(f.Fd()), how); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return func() { _ = f.Close() }, nil
}
