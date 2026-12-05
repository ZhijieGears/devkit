package machinelock

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	poll   = time.Second
	report = time.Minute
)

var ErrWaited = errors.New("gave up waiting for the machine lock")

func Take(exclusive bool, name, what string, wait time.Duration, log io.Writer) (func(), error) {
	return take(filepath.Join(os.TempDir(), "gearbench.lock"), exclusive, name, what, wait, log)
}

func take(p string, exclusive bool, name, what string, wait time.Duration, log io.Writer) (func(), error) {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // the lock file in the system's temporary directory, as designed
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	start := time.Now()
	next := start
	for {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, err
		}
		now := time.Now()
		if wait > 0 && now.Sub(start) >= wait {
			_ = f.Close()
			return nil, fmt.Errorf("%w (%s) after %s; it is held by %s", ErrWaited, p, wait, holder(p, exclusive, now))
		}
		if !now.Before(next) {
			if _, err := fmt.Fprintf(log, "%s: waiting for the machine lock (%s), held by %s\n", name, p, holder(p, exclusive, now)); err != nil {
				_ = f.Close()
				return nil, err
			}
			next = now.Add(report)
		}
		sleep := poll
		if wait > 0 {
			sleep = min(sleep, wait-now.Sub(start))
		}
		time.Sleep(sleep)
	}
	if exclusive {
		record := fmt.Sprintf("%d\t%s\t%s\n", os.Getpid(), time.Now().Format(time.RFC3339), what)
		if err := f.Truncate(0); err != nil {
			_ = f.Close()
			return nil, err
		}
		if _, err := f.WriteAt([]byte(record), 0); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return func() {
		if exclusive {
			_ = f.Truncate(0)
		}
		_ = f.Close()
	}, nil
}

func holder(p string, exclusive bool, now time.Time) string {
	if pid, since, what, ok := record(p); ok {
		return fmt.Sprintf("pid %d (%s), since %s, %s ago", pid, what, since.Format("2006-01-02 15:04:05"), now.Sub(since).Round(time.Second))
	}
	if exclusive {
		return "one or more checks (gearcheck), which share the lock and leave no record"
	}
	return "a measurement that has not written its record yet"
}

func record(p string) (int, time.Time, string, bool) {
	b, err := os.ReadFile(p) //nolint:gosec // the lock file in the system's temporary directory, as designed
	if err != nil {
		return 0, time.Time{}, "", false
	}
	fields := strings.SplitN(strings.TrimSuffix(string(b), "\n"), "\t", 3)
	if len(fields) != 3 {
		return 0, time.Time{}, "", false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, time.Time{}, "", false
	}
	since, err := time.Parse(time.RFC3339, fields[1])
	if err != nil {
		return 0, time.Time{}, "", false
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return 0, time.Time{}, "", false
	}
	return pid, since, fields[2], true
}
