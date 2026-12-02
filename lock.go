package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ServeInfo is the content of serve.lock: who holds the single-instance lock.
type ServeInfo struct {
	PID     int    `json:"pid"`
	Addr    string `json:"addr"`
	Started string `json:"started"`
}

// URL is where the running serve answers.
func (s ServeInfo) URL() string { return "http://" + s.Addr }

// stateDir is $XDG_STATE_HOME/mrdash, else ~/.local/state/mrdash (same base as audit.go).
func stateDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "mrdash"), nil
}

// stateFile returns the path of a file in the state dir, creating the dir (0700).
func stateFile(name string) (string, error) {
	dir, err := stateDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// readServeInfo parses the lock content; empty or broken content gives a zero value.
func readServeInfo(f *os.File) *ServeInfo {
	info := &ServeInfo{}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return info
	}
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return info
	}
	_ = json.Unmarshal(b, info)
	return info
}

// acquireServeLock takes the single-instance lock for `serve`. If another live process holds it,
// it returns that process in running (release and err nil). A dead holder's lock is free (flock).
func acquireServeLock(addr string) (release func(), running *ServeInfo, err error) {
	path, err := stateFile("serve.lock")
	if err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		defer f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, readServeInfo(f), nil
		}
		return nil, nil, err
	}
	info := ServeInfo{PID: os.Getpid(), Addr: addr, Started: time.Now().Format(time.RFC3339)}
	b, _ := json.Marshal(info)
	if err = f.Truncate(0); err == nil {
		if _, err = f.WriteAt(b, 0); err == nil {
			err = f.Sync()
		}
	}
	if err != nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		return nil, nil, err
	}
	// The fd stays open for the process lifetime: closing it would drop the lock.
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil, nil
}

// runningServe reports a serve held by another live process, for CLI commands.
func runningServe() (*ServeInfo, bool) {
	path, err := stateDir()
	if err != nil {
		return nil, false
	}
	f, err := os.Open(filepath.Join(path, "serve.lock"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	// A shared probe lock: probes never block each other, and an exclusive holder makes it fail.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return nil, false
	}
	info := readServeInfo(f)
	if info.Addr == "" {
		return nil, false
	}
	return info, true
}
