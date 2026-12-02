package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestHelperServeLock is a subprocess: it holds the serve lock until stdin closes.
func TestHelperServeLock(t *testing.T) {
	if os.Getenv("MRDASH_LOCK_HELPER") != "1" {
		t.Skip("subprocess helper")
	}
	release, running, err := acquireServeLock("127.0.0.1:7421")
	if err != nil || running != nil {
		os.Stdout.WriteString("failed\n")
		os.Exit(1)
	}
	defer release()
	os.Stdout.WriteString("ready\n")
	bufio.NewReader(os.Stdin).ReadByte() // blocks until the parent closes stdin
}

func TestServeLockSecondSeesFirst(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	release, running, err := acquireServeLock("127.0.0.1:7420")
	if err != nil || running != nil || release == nil {
		t.Fatalf("first acquire: release=%v running=%v err=%v", release != nil, running, err)
	}

	// flock is per open file description: a second open in the same process conflicts like another process.
	rel2, running, err := acquireServeLock("127.0.0.1:9999")
	if err != nil || rel2 != nil || running == nil {
		t.Fatalf("second acquire should see the first: running=%v err=%v", running, err)
	}
	if running.PID != os.Getpid() || running.Addr != "127.0.0.1:7420" {
		t.Errorf("running = %+v", running)
	}
	if running.URL() != "http://127.0.0.1:7420" {
		t.Errorf("URL = %q", running.URL())
	}

	if info, ok := runningServe(); !ok || info.Addr != "127.0.0.1:7420" {
		t.Errorf("runningServe while held = %+v, %v", info, ok)
	}

	release()
	if _, ok := runningServe(); ok {
		t.Error("runningServe true after release")
	}
	rel3, running, err := acquireServeLock("127.0.0.1:7422")
	if err != nil || running != nil || rel3 == nil {
		t.Fatalf("acquire after release: running=%v err=%v", running, err)
	}
	rel3()
}

func TestServeLockContentIsJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	release, _, err := acquireServeLock("127.0.0.1:7420")
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	path := filepath.Join(dir, "mrdash", "serve.lock")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var info ServeInfo
	if err := json.Unmarshal(b, &info); err != nil {
		t.Fatalf("not JSON: %q: %v", b, err)
	}
	if info.PID != os.Getpid() || info.Addr != "127.0.0.1:7420" {
		t.Errorf("info = %+v", info)
	}
	if _, err := time.Parse(time.RFC3339, info.Started); err != nil {
		t.Errorf("started %q: %v", info.Started, err)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", st.Mode().Perm())
	}
	sd, _ := os.Stat(filepath.Dir(path))
	if sd.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", sd.Mode().Perm())
	}
}

func TestServeLockBrokenContent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	if _, ok := runningServe(); ok {
		t.Error("runningServe true without a lock file")
	}
	if err := os.MkdirAll(filepath.Join(dir, "mrdash"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mrdash", "serve.lock"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A leftover file nobody holds is free: it is taken over.
	release, running, err := acquireServeLock("127.0.0.1:7420")
	if err != nil || running != nil {
		t.Fatalf("take over: running=%v err=%v", running, err)
	}
	release()
}

func TestServeLockOtherProcess(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperServeLock$")
	cmd.Env = append(os.Environ(), "MRDASH_LOCK_HELPER=1")
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	line, _ := bufio.NewReader(stdout).ReadString('\n')
	if line != "ready\n" {
		t.Fatalf("helper said %q", line)
	}

	_, running, err := acquireServeLock("127.0.0.1:7420")
	if err != nil || running == nil {
		t.Fatalf("expected the helper to hold the lock: running=%v err=%v", running, err)
	}
	if running.PID != cmd.Process.Pid || running.Addr != "127.0.0.1:7421" {
		t.Errorf("running = %+v, helper pid %d", running, cmd.Process.Pid)
	}
	if _, ok := runningServe(); !ok {
		t.Error("runningServe false while the helper holds the lock")
	}

	stdin.Close() // the holder exits: its lock is free at once
	cmd.Wait()
	release, running, err := acquireServeLock("127.0.0.1:7420")
	if err != nil || running != nil {
		t.Fatalf("take over after the holder died: running=%v err=%v", running, err)
	}
	release()
}
