package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHelperLimiterProcess is a subprocess: 4 waitTurn calls, each printing its start time.
func TestHelperLimiterProcess(t *testing.T) {
	if os.Getenv("MRDASH_LIMITER_HELPER") != "1" {
		t.Skip("subprocess helper")
	}
	for i := 0; i < 4; i++ {
		if err := waitTurn(context.Background()); err != nil {
			t.Fatal(err)
		}
		fmt.Println(time.Now().UnixNano())
	}
}

func readLimiterState(t *testing.T) limiterState {
	t.Helper()
	dir, _ := stateDir()
	b, err := os.ReadFile(filepath.Join(dir, "ratelimit.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s limiterState
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLimitSingleProcess(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "60")
	t.Setenv("MRDASH_RATE_BURST", "3")

	start := time.Now()
	var at []time.Duration
	for i := 0; i < 5; i++ {
		if err := waitTurn(context.Background()); err != nil {
			t.Fatal(err)
		}
		at = append(at, time.Since(start))
	}
	if at[2] > 300*time.Millisecond {
		t.Errorf("burst of 3 should be immediate, third at %v", at[2])
	}
	if at[3] < 700*time.Millisecond || at[3] > 1600*time.Millisecond {
		t.Errorf("4th call should wait about 1 s, at %v", at[3])
	}
	if at[4] < at[3]+700*time.Millisecond {
		t.Errorf("5th call should wait about 1 s after the 4th: %v then %v", at[3], at[4])
	}
}

func TestLimitContextCancel(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "1")
	t.Setenv("MRDASH_RATE_BURST", "1")
	if err := waitTurn(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := waitTurn(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline exceeded", err)
	}
}

func TestLimitMultiProcessCeiling(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const procs, burst = 4, 4 // 120/min = 2 per second

	outs := make([]bytes.Buffer, procs)
	cmds := make([]*exec.Cmd, procs)
	for i := range cmds {
		cmds[i] = exec.Command(os.Args[0], "-test.run=^TestHelperLimiterProcess$")
		cmds[i].Env = append(os.Environ(), "MRDASH_LIMITER_HELPER=1",
			"MRDASH_RATE_PER_MIN=120", "MRDASH_RATE_BURST="+strconv.Itoa(burst))
		cmds[i].Stdout = &outs[i]
	}
	for _, c := range cmds {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatalf("helper %d: %v\n%s", i, err, outs[i].String())
		}
	}

	var ts []int64
	for i := range outs {
		sc := bufio.NewScanner(&outs[i])
		for sc.Scan() {
			if n, err := strconv.ParseInt(strings.TrimSpace(sc.Text()), 10, 64); err == nil {
				ts = append(ts, n)
			}
		}
	}
	if len(ts) != procs*4 {
		t.Fatalf("got %d timestamps, want %d", len(ts), procs*4)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })

	// Ceiling: in any window of 1 s at most burst + rate*1s = 6 requests started.
	for i := range ts {
		n := 0
		for j := i; j < len(ts) && ts[j]-ts[i] < int64(time.Second); j++ {
			n++
		}
		if n > burst+2 {
			t.Errorf("%d requests within 1 s starting at #%d, ceiling is %d", n, i, burst+2)
		}
	}
	// 16 requests = 4 burst + 12 refills at 2/s = 6 s.
	if span := time.Duration(ts[len(ts)-1] - ts[0]); span < 5*time.Second {
		t.Errorf("16 requests finished in %v, the shared limit should take about 6 s", span)
	}
}

func TestLimitBackoff(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "600")
	t.Setenv("MRDASH_RATE_BURST", "10")

	t0 := time.Now()
	reportRateLimitedAt(t0)
	s := readLimiterState(t)
	if got := time.Duration(s.BackoffUntil - t0.UnixNano()); got != time.Second || s.BackoffStep != 1 {
		t.Errorf("first 429: backoff %v step %d, want 1s step 1", got, s.BackoffStep)
	}

	// A 429 inside the window (other in-flight requests) does not escalate.
	reportRateLimitedAt(t0.Add(100 * time.Millisecond))
	if s2 := readLimiterState(t); s2.BackoffStep != 1 {
		t.Errorf("in-window 429 escalated to step %d", s2.BackoffStep)
	}

	t1 := t0.Add(1100 * time.Millisecond)
	reportRateLimitedAt(t1)
	s = readLimiterState(t)
	if got := time.Duration(s.BackoffUntil - t1.UnixNano()); got != 2*time.Second || s.BackoffStep != 2 {
		t.Errorf("second 429: backoff %v step %d, want 2s step 2", got, s.BackoffStep)
	}

	// Step is capped at 64 s.
	at := t1
	for i := 0; i < 10; i++ {
		at = time.Unix(0, readLimiterState(t).BackoffUntil).Add(time.Millisecond)
		reportRateLimitedAt(at)
	}
	s = readLimiterState(t)
	if got := time.Duration(s.BackoffUntil - at.UnixNano()); got != 64*time.Second || s.BackoffStep != maxBackoffStep {
		t.Errorf("capped: backoff %v step %d", got, s.BackoffStep)
	}

	reportOK()
	if s = readLimiterState(t); s.BackoffStep != 0 {
		t.Errorf("reportOK left step %d", s.BackoffStep)
	}
}

func TestLimitWaitsForBackoff(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "600")
	t.Setenv("MRDASH_RATE_BURST", "10")

	reportRateLimited() // backoff 1 s
	start := time.Now()
	if err := waitTurn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 800*time.Millisecond || d > 2*time.Second {
		t.Errorf("waitTurn during backoff took %v, want about 1 s", d)
	}
}

func TestLimitUnlimited(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("MRDASH_RATE_PER_MIN", "0")

	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = waitTurn(context.Background())
		}()
	}
	wg.Wait()
	reportRateLimited()
	reportOK()
	if time.Since(start) > time.Second {
		t.Error("unlimited mode waited")
	}
	if _, err := os.Stat(filepath.Join(dir, "mrdash")); !os.IsNotExist(err) {
		t.Errorf("unlimited mode touched the state dir: %v", err)
	}
}

func TestLimitBrokenStateIsFullBucket(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("MRDASH_RATE_PER_MIN", "60")
	t.Setenv("MRDASH_RATE_BURST", "2")
	if err := os.MkdirAll(filepath.Join(dir, "mrdash"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mrdash", "ratelimit.json"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for i := 0; i < 2; i++ {
		if err := waitTurn(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if time.Since(start) > 300*time.Millisecond {
		t.Error("broken state should give a full bucket")
	}
}

func TestIsRateLimited(t *testing.T) {
	cases := []struct {
		err  error
		body string
		want bool
	}{
		{errors.New("exit status 1: HTTP 429 Too Many Requests"), "", true},
		{nil, "Retry later", true},
		{nil, `{"message":"429 Too Many Requests"}`, true},
		{errors.New("exit status 1: HTTP 500"), "", false},
		{nil, `{"data":{"project":{"title":"fix MR 4290"}}}`, false},
		{nil, `{"data":"` + strings.Repeat("x", 3000) + ` too many requests"}`, false},
		{nil, "", false},
	}
	for i, c := range cases {
		if got := isRateLimited(c.err, []byte(c.body)); got != c.want {
			t.Errorf("case %d: got %v, want %v", i, got, c.want)
		}
	}
}

// A 429 from GitLab (here a fake endpoint) puts every mrdash process in backoff.
func TestPost429StartsSharedBackoff(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "600")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"message":"429 Too Many Requests"}`))
	}))
	defer srv.Close()
	t.Setenv("MRDASH_GRAPHQL_URL", srv.URL)
	if _, err := post(context.Background(), []byte(`{}`)); err == nil {
		t.Fatal("a 429 must be an error")
	}
	var until int64
	_, burst := limitConfig()
	withLimiter(burst, func(s *limiterState, now time.Time) bool { until = s.BackoffUntil; return false })
	if until <= time.Now().UnixNano() {
		t.Fatalf("no backoff after a 429: %d", until)
	}
}

// The limiter tests above count single tokens; the reserve has its own test below.
func TestMain(m *testing.M) {
	os.Setenv("MRDASH_RATE_RESERVE", "0")
	os.Exit(m.Run())
}

// After a full load the bucket is nearly empty: background polls wait, a click does not.
func TestLimitInteractiveUsesTheReserve(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "6") // one token per 10 s
	t.Setenv("MRDASH_RATE_BURST", "5")
	t.Setenv("MRDASH_RATE_RESERVE", "3")

	// Background takes the 2 tokens above the reserve, then has to wait.
	for i := 0; i < 2; i++ {
		if err := waitTurn(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := waitTurn(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("background must leave the reserve alone, got %v", err)
	}
	// Clicks use the reserve at once.
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := waitTurn(interactive(context.Background())); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Errorf("interactive requests waited %v with the reserve free", d)
	}
}
