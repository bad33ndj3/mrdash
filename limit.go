package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"syscall"
	"time"
)

const (
	defaultRatePerMin = 30
	defaultRateBurst  = 60
	defaultReserve    = 15 // tokens that background requests leave for clicks
	maxBackoffStep    = 6  // 2^6 = 64 s
)

// limiterState is ratelimit.json: one token bucket plus 429 backoff, shared by all mrdash processes.
type limiterState struct {
	Tokens       float64 `json:"tokens"`
	Updated      int64   `json:"updated"`      // unix nano
	BackoffUntil int64   `json:"backoffUntil"` // unix nano
	BackoffStep  int     `json:"backoffStep"`
}

type prioKey struct{}

// interactive marks a request that a person waits for (a click, the CLI's write): it may use the
// reserve that background polls and loads leave untouched, so it never queues behind them.
func interactive(ctx context.Context) context.Context { return context.WithValue(ctx, prioKey{}, true) }

func isInteractive(ctx context.Context) bool { v, _ := ctx.Value(prioKey{}).(bool); return v }

// reserveOf is the part of the bucket only interactive requests may use (MRDASH_RATE_RESERVE).
func reserveOf(burst int) float64 {
	r := defaultReserve
	if n, err := strconv.Atoi(os.Getenv("MRDASH_RATE_RESERVE")); err == nil && n >= 0 {
		r = n
	}
	return float64(min(r, burst-1))
}

// limitConfig reads the env on every call so tests can change it. rate 0 means unlimited.
func limitConfig() (rate, burst int) {
	rate, burst = defaultRatePerMin, defaultRateBurst
	if fileRate >= 0 { // rate_per_min in config.toml
		rate = fileRate
	}
	if n, err := strconv.Atoi(os.Getenv("MRDASH_RATE_PER_MIN")); err == nil && n >= 0 {
		rate = n
	}
	if n, err := strconv.Atoi(os.Getenv("MRDASH_RATE_BURST")); err == nil && n >= 1 {
		burst = n
	}
	return rate, burst
}

// withLimiter runs fn on the shared state under an exclusive flock. fn returns true to save the state.
func withLimiter(burst int, fn func(s *limiterState, now time.Time) bool) error {
	lockPath, err := stateFile("ratelimit.lock")
	if err != nil {
		return err
	}
	lf, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)

	statePath, err := stateFile("ratelimit.json")
	if err != nil {
		return err
	}
	s := limiterState{Tokens: float64(burst)}
	if b, err := os.ReadFile(statePath); err == nil {
		var in limiterState
		if json.Unmarshal(b, &in) == nil && in.Updated > 0 {
			s = in
		}
	}
	if !fn(&s, time.Now()) {
		return nil
	}
	b, _ := json.Marshal(s)
	return writeAtomic(statePath, b)
}

// refill adds the tokens earned since s.Updated, capped at burst.
func (s *limiterState) refill(now time.Time, rate, burst int) {
	elapsed := now.UnixNano() - s.Updated
	if s.Updated > 0 && elapsed > 0 {
		s.Tokens += float64(elapsed) / float64(time.Minute) * float64(rate)
	}
	s.Tokens = math.Min(s.Tokens, float64(burst))
	s.Updated = now.UnixNano()
}

// waitTurn blocks until this process may start one GitLab request. The flock is never held while
// sleeping. A background request waits until the bucket holds more than the reserve; an interactive
// one only needs one token.
func waitTurn(ctx context.Context) error {
	rate, burst := limitConfig()
	if rate == 0 {
		return nil
	}
	need := 1.0
	if !isInteractive(ctx) {
		need += reserveOf(burst)
	}
	for {
		var wait time.Duration
		err := withLimiter(burst, func(s *limiterState, now time.Time) bool {
			s.refill(now, rate, burst)
			if now.UnixNano() < s.BackoffUntil {
				wait = time.Duration(s.BackoffUntil - now.UnixNano())
				return false
			}
			if s.Tokens >= need {
				s.Tokens--
				wait = 0
				return true
			}
			wait = time.Duration((need - s.Tokens) / float64(rate) * float64(time.Minute))
			return false
		})
		if err != nil {
			return nil // state dir unusable: fail open rather than block reads
		}
		if wait <= 0 {
			return nil
		}
		t := time.NewTimer(wait + 5*time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// reportRateLimited records an HTTP 429: every process backs off 2^step seconds (1 s up to 64 s).
func reportRateLimited() { reportRateLimitedAt(time.Now()) }

func reportRateLimitedAt(at time.Time) {
	rate, burst := limitConfig()
	if rate == 0 {
		return
	}
	_ = withLimiter(burst, func(s *limiterState, now time.Time) bool {
		// Requests already in flight all report 429 together: escalate once per backoff window.
		if at.UnixNano() < s.BackoffUntil {
			return false
		}
		s.BackoffUntil = at.Add(time.Duration(1<<s.BackoffStep) * time.Second).UnixNano()
		if s.BackoffStep < maxBackoffStep {
			s.BackoffStep++
		}
		if s.Updated == 0 {
			s.Updated = now.UnixNano()
		}
		return true
	})
}

// reportOK resets the backoff step after a successful request; it only writes when the step was set.
func reportOK() {
	rate, burst := limitConfig()
	if rate == 0 {
		return
	}
	_ = withLimiter(burst, func(s *limiterState, _ time.Time) bool {
		if s.BackoffStep == 0 {
			return false
		}
		s.BackoffStep = 0
		return true
	})
}

var rateLimitText = regexp.MustCompile(`(?i)(http|status|code)\W{0,3}429\b|too many requests|retry later`)

// isRateLimited reports whether glab's error or body says GitLab answered 429.
func isRateLimited(err error, body []byte) bool {
	if err != nil && rateLimitText.MatchString(err.Error()) {
		return true
	}
	// A real 429 body is short; a large JSON body may merely contain such words in an MR title.
	return len(body) < 2048 && rateLimitText.Match(body)
}
