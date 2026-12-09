package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"time"
)

// Every GitLab read for the snapshot runs in one of two lanes:
//
//	check  compares every open MR with GitLab, re-reads what differs (check.go). Seconds.
//	full   reads everything again: open and merged MRs, notes, threads (load). About a minute.
//
// Each lane runs one job at a time, and the two lanes run side by side, so a slow full load never
// holds up a check. A request to the check lane is answered by the first check that starts after
// it: a click never gets data older than the click. A request to the full lane joins a full load
// that already runs (it is slow, and its data is at most that old).
//
// While a page listens (serve), the poller asks for a check every pollEvery and for a full load
// every fullEvery, the full load only when no check runs: when a page comes back after a long
// time, the check makes the open MRs true in seconds and the full load follows. The server tells
// the page what runs and how it went (SyncStatus); the page shows only that, it never guesses.

type laneKind int

const (
	laneCheck laneKind = iota
	laneFull
)

func (k laneKind) String() string { return [...]string{"check", "full"}[k] }

// lane is one single-flight queue. All fields are guarded by Store.mu.
type lane struct {
	active    bool         // the lane's goroutine runs
	running   bool         // a job runs
	since     time.Time    // start of the running job
	lastStart time.Time    // start of the newest job
	lastOK    time.Time    // start of the newest job that worked
	err       error        // the newest finished job failed; nil when it worked
	errAt     time.Time    // when that job finished
	queued    bool         // a request waits for the next job
	queuedAt  time.Time    // when the first of those came in
	click     bool         // a click waits for the next job
	jobClick  bool         // the running job is for a click
	waiting   []chan error // requests for the next job
	current   []chan error // requests the running job answers
	cancel    func()       // stops the running job
}

// SyncStatus is what the page shows about freshness. Times are RFC 3339; "" means not yet.
type SyncStatus struct {
	CheckedAt  string `json:"checkedAt"`            // every open MR matched GitLab at this time
	LoadedAt   string `json:"loadedAt"`             // start of the last full load (merged MRs, history)
	Checking   string `json:"checking,omitempty"`   // a check runs since then
	Loading    string `json:"loading,omitempty"`    // a full load runs since then
	CheckError string `json:"checkError,omitempty"` // the last check failed
	LoadError  string `json:"loadError,omitempty"`  // the last full load failed
	ErrorAt    string `json:"errorAt,omitempty"`    // when the newest of those failed
}

func envSeconds(name string, def time.Duration) time.Duration {
	if v, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil && v > 0 {
		return time.Duration(v * float64(time.Second))
	}
	return def
}

var (
	pollEvery = envSeconds("MRDASH_POLL_SECONDS", 30*time.Second)
	fullEvery = envSeconds("MRDASH_FULL_SECONDS", time.Hour)
)

// comeBackCheck: a page that (re)connects gets a check, unless one started this recently.
const comeBackCheck = 10 * time.Second

func (s *Store) laneOf(k laneKind) *lane {
	if k == laneFull {
		return &s.full
	}
	return &s.checks
}

// Request asks a lane for a job and returns a channel that gets its result. click: a person waits
// for it; the job may use the rate limiter's reserve, and a background check makes way for it.
func (s *Store) Request(k laneKind, click bool) <-chan error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requestLocked(k, click)
}

func (s *Store) requestLocked(k laneKind, click bool) <-chan error {
	l := s.laneOf(k)
	done := make(chan error, 1)
	if l.running && k == laneFull {
		l.current = append(l.current, done) // join the running full load
		return done
	}
	l.waiting = append(l.waiting, done)
	if !l.queued {
		l.queued, l.queuedAt = true, time.Now()
	}
	l.click = l.click || click
	if click && l.running && !l.jobClick && l.cancel != nil {
		l.cancel() // a background check that waits for the rate limiter makes way
	}
	if !l.active {
		l.active = true
		go s.runLane(l, k)
	}
	return done
}

// Wait asks a lane for a job and waits for it, or for ctx.
func (s *Store) Wait(ctx context.Context, k laneKind, click bool) error {
	select {
	case err := <-s.Request(k, click):
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// runLane runs the queued jobs of one lane, one at a time, until none is queued.
func (s *Store) runLane(l *lane, k laneKind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for l.queued {
		ctx, cancel := context.WithCancel(context.Background())
		if l.click {
			ctx = interactive(ctx)
		}
		started := time.Now()
		l.current, l.waiting = l.waiting, nil
		l.jobClick, l.click, l.queued = l.click, false, false
		l.running, l.since, l.lastStart, l.cancel = true, started, started, cancel
		s.notifyLocked(nil, false)
		s.mu.Unlock()

		var err error
		if k == laneFull {
			err = s.loadFull(ctx, started)
		} else {
			check := s.checker
			if check == nil {
				check = s.check
			}
			err = check(ctx, started)
			if errors.Is(err, errNeedsFull) {
				err = s.Wait(ctx, laneFull, isInteractive(ctx))
			}
		}
		cancel()

		s.mu.Lock()
		answered := l.current
		l.running, l.current, l.cancel = false, nil, nil
		if errors.Is(err, context.Canceled) && !l.jobClick {
			// A click stopped this background job: its requests wait for the next one, no error.
			l.waiting = append(answered, l.waiting...)
			l.queued = true
			continue
		}
		l.err, l.errAt = err, time.Now()
		if err == nil {
			l.lastOK = started
		}
		for _, ch := range answered {
			ch <- err
		}
		s.notifyLocked(nil, false)
	}
	l.active = false
}

// loadFull reads everything again and installs it. A partial snapshot (open MRs only) goes in
// first when there is nothing at all.
func (s *Store) loadFull(ctx context.Context, started time.Time) error {
	loader := s.loader
	if loader == nil {
		loader = load
	}
	snap, err := loader(ctx, s.cfg, func(p *Snapshot) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.snap == nil {
			s.snap = p
			s.notifyLocked(nil, true)
		}
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.keepNewerLocked(snap, started)
	s.snap = snap
	s.notifyLocked(nil, true)
	s.mu.Unlock()
	s.saveCache(snap)
	return nil
}

// saveCache writes snap to the disk cache, for the next start. Best effort.
func (s *Store) saveCache(snap *Snapshot) {
	if err := writeCache(s.cacheFile(), snap); err != nil && timingOn() {
		os.Stderr.WriteString("writing cache failed: " + err.Error() + "\n")
	}
}

// Status is the lanes and the snapshot times, for the page.
func (s *Store) Status() SyncStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *Store) statusLocked() SyncStatus {
	var st SyncStatus
	if s.snap != nil && !s.snap.Partial {
		st.CheckedAt, st.LoadedAt = s.snap.GeneratedAt, s.snap.LoadedAt
	}
	stamp := func(t time.Time) string { return t.Format(time.RFC3339) }
	busy := func(l *lane) string { // queued counts: it starts as soon as the lane is free
		switch {
		case l.running:
			return stamp(l.since)
		case l.queued:
			return stamp(l.queuedAt)
		}
		return ""
	}
	st.Checking, st.Loading = busy(&s.checks), busy(&s.full)
	var errAt time.Time
	if e := s.checks.err; e != nil && !errors.Is(e, context.Canceled) {
		st.CheckError, errAt = e.Error(), s.checks.errAt
	}
	if e := s.full.err; e != nil && !errors.Is(e, context.Canceled) {
		st.LoadError = e.Error()
		if s.full.errAt.After(errAt) {
			errAt = s.full.errAt
		}
	}
	if !errAt.IsZero() {
		st.ErrorAt = stamp(errAt)
	}
	return st
}

// RunPoller asks for checks and full loads while a page listens (see Subscribe). It stops with ctx.
func (s *Store) RunPoller(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.mu.Lock()
		if len(s.subs) > 0 {
			s.pollLocked(time.Now())
		}
		s.mu.Unlock()
	}
}

// pollLocked asks for what is due at now.
func (s *Store) pollLocked(now time.Time) {
	c, f := &s.checks, &s.full
	if !c.running && !c.queued && now.Sub(c.lastStart) >= pollEvery {
		s.requestLocked(laneCheck, false)
	}
	if c.running || c.queued || f.running || f.queued || now.Sub(f.lastStart) < fullEvery {
		return // the check goes first; a failed full load waits a full period
	}
	if s.snap == nil || s.snap.Partial {
		return
	}
	if at, err := time.Parse(time.RFC3339, s.snap.LoadedAt); err != nil || now.Sub(at) >= fullEvery {
		s.requestLocked(laneFull, false)
	}
}

// comeBackLocked: a page (re)connected. Nothing was checked while nobody looked: check now.
func (s *Store) comeBackLocked() {
	c := &s.checks
	if !c.running && !c.queued && time.Since(c.lastStart) >= comeBackCheck && s.snap != nil {
		s.requestLocked(laneCheck, false)
	}
}
