package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// gate is a job a test lets finish: each started job takes the next release.
type gate struct {
	started atomic.Int32
	release chan error
}

func newGate() *gate { return &gate{release: make(chan error)} }

func (g *gate) job(ctx context.Context) error {
	g.started.Add(1)
	select {
	case err := <-g.release:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func laneStore(t *testing.T, checks, loads *gate) *Store {
	s := &Store{cfg: testCfg, cachePath: filepath.Join(t.TempDir(), "snapshot.json")}
	s.snap = testSnap("start")
	s.checker = func(ctx context.Context, _ time.Time) error { return checks.job(ctx) }
	s.loader = func(ctx context.Context, _ Config, _ func(*Snapshot)) (*Snapshot, error) {
		if err := loads.job(ctx); err != nil {
			return nil, err
		}
		return testSnap("vol"), nil
	}
	return s
}

func waitErr(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("geen antwoord")
		return nil
	}
}

func pending(ch <-chan error) bool {
	select {
	case <-ch:
		return false
	case <-time.After(30 * time.Millisecond):
		return true
	}
}

// A click is answered by a check that starts after it, never by one that already ran.
func TestCheckRequestWaitsForACheckThatStartsLater(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	first := s.Request(laneCheck, true)
	eventually(t, "eerste check", func() bool { return checks.started.Load() == 1 })
	second, third := s.Request(laneCheck, true), s.Request(laneCheck, true)
	checks.release <- nil
	if err := waitErr(t, first); err != nil {
		t.Fatal(err)
	}
	if !pending(second) {
		t.Fatal("de tweede klik kreeg het antwoord van een check die al liep")
	}
	eventually(t, "tweede check", func() bool { return checks.started.Load() == 2 })
	checks.release <- nil
	if waitErr(t, second) != nil || waitErr(t, third) != nil {
		t.Fatal("tweede en derde klik delen de volgende check")
	}
	if n := checks.started.Load(); n != 2 {
		t.Errorf("%d checks, want 2", n)
	}
}

// A full load never holds up a check: the two lanes run side by side.
func TestCheckRunsWhileAFullLoadRuns(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	full := s.Request(laneFull, false)
	eventually(t, "full load loopt", func() bool { return loads.started.Load() == 1 })
	check := s.Request(laneCheck, true)
	eventually(t, "check loopt naast de load", func() bool { return checks.started.Load() == 1 })
	st := s.Status()
	if st.Checking == "" || st.Loading == "" {
		t.Errorf("status moet beide tonen: %+v", st)
	}
	checks.release <- nil
	if err := waitErr(t, check); err != nil {
		t.Fatal(err)
	}
	if !pending(full) {
		t.Fatal("full load klaar zonder release")
	}
	loads.release <- nil
	if err := waitErr(t, full); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Checking != "" || st.Loading != "" {
		t.Errorf("na afloop loopt niets meer: %+v", st)
	}
}

// A click stops a background check (it may wait for the rate limiter); the click's check runs at
// once, and the background request gets that answer, without an error in the status.
func TestClickMakesABackgroundCheckMakeWay(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	bg := s.Request(laneCheck, false)
	eventually(t, "achtergrond-check", func() bool { return checks.started.Load() == 1 })
	click := s.Request(laneCheck, true)
	eventually(t, "check van de klik", func() bool { return checks.started.Load() == 2 })
	if st := s.Status(); st.CheckError != "" {
		t.Errorf("een gestopte achtergrond-check is geen fout: %+v", st)
	}
	checks.release <- nil
	if waitErr(t, click) != nil || waitErr(t, bg) != nil {
		t.Fatal("beide verzoeken krijgen de check van de klik")
	}
}

// A check that cannot answer (no full snapshot, too many changes) waits for the full lane.
func TestCheckThatNeedsAFullLoadWaitsForIt(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	check := s.Request(laneCheck, true)
	eventually(t, "check", func() bool { return checks.started.Load() == 1 })
	checks.release <- errNeedsFull
	eventually(t, "full load", func() bool { return loads.started.Load() == 1 })
	if !pending(check) {
		t.Fatal("check klaar voor de full load")
	}
	loads.release <- nil
	if err := waitErr(t, check); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.Get(false); title(g) != "vol" {
		t.Errorf("snapshot %q", title(g))
	}
}

// Errors stay in the status until the same lane works again.
func TestStatusKeepsTheErrorUntilTheLaneWorks(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	ch := s.Request(laneCheck, true)
	eventually(t, "check", func() bool { return checks.started.Load() == 1 })
	checks.release <- errors.New("GitLab 502")
	waitErr(t, ch)
	if st := s.Status(); st.CheckError != "GitLab 502" || st.ErrorAt == "" {
		t.Fatalf("status %+v", st)
	}
	ch = s.Request(laneCheck, true)
	eventually(t, "tweede check", func() bool { return checks.started.Load() == 2 })
	checks.release <- nil
	waitErr(t, ch)
	if st := s.Status(); st.CheckError != "" || st.ErrorAt != "" {
		t.Fatalf("een check die werkt wist de fout: %+v", st)
	}
}

// The poller: a check every pollEvery; a full load when the snapshot is older than fullEvery, but
// only after the check (a page that comes back sees true open MRs in seconds, not a minute).
func TestPollerChecksFirstThenLoads(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	s.snap.LoadedAt = time.Now().Add(-3 * time.Hour).Format(time.RFC3339)
	s.mu.Lock()
	s.pollLocked(time.Now())
	s.mu.Unlock()
	eventually(t, "check", func() bool { return checks.started.Load() == 1 })
	if loads.started.Load() != 0 {
		t.Fatal("full load voor de check")
	}
	checks.release <- nil
	eventually(t, "check klaar", func() bool { return s.Status().Checking == "" })
	s.mu.Lock()
	s.pollLocked(time.Now())
	s.mu.Unlock()
	eventually(t, "full load na de check", func() bool { return loads.started.Load() == 1 })
	if checks.started.Load() != 1 {
		t.Error("geen tweede check binnen pollEvery")
	}
	loads.release <- nil
}

// A page that connects gets the status at once, and a check when none ran in the last seconds.
func TestSubscribeSendsStatusAndChecks(t *testing.T) {
	checks, loads := newGate(), newGate()
	s := laneStore(t, checks, loads)
	ch, done := s.Subscribe()
	defer done()
	select {
	case ev := <-ch:
		if !ev.Data || ev.GeneratedAt == "" {
			t.Errorf("eerste event %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("geen status bij verbinden")
	}
	eventually(t, "check bij terugkomen", func() bool { return checks.started.Load() == 1 })
	checks.release <- nil
	_, done2 := s.Subscribe() // a second tab right after: no second check
	defer done2()
	time.Sleep(30 * time.Millisecond)
	if n := checks.started.Load(); n != 1 {
		t.Errorf("%d checks; binnen comeBackCheck geen nieuwe", n)
	}
}
