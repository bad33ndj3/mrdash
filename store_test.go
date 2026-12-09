package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func partialOf(title string) *Snapshot {
	s := testSnap(title)
	s.Partial = true
	return s
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("na 5 s nog niet: %s", what)
}

func title(s *Snapshot) string { return s.MRs["b!1"].Title }

func TestStoreServesCacheThenReplacesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := writeCache(path, testSnap("uit de cache")); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	s := &Store{cfg: testCfg, cachePath: path, loader: func(context.Context, Config, func(*Snapshot)) (*Snapshot, error) {
		<-release
		return testSnap("vers"), nil
	}}

	got, err := s.Get(false)
	if err != nil {
		t.Fatal(err)
	}
	if title(got) != "uit de cache" {
		t.Fatalf("eerste Get: titel %q; wil de cache", title(got))
	}
	if st := s.Status(); st.Loading == "" || st.CheckedAt != got.GeneratedAt {
		t.Errorf("status tijdens het laden: %+v", st)
	}
	close(release)
	eventually(t, "verse snapshot in geheugen", func() bool { g, _ := s.Get(false); return title(g) == "vers" })
	g, _ := s.Get(false)
	if title(g) != "vers" || g.Partial {
		t.Errorf("na verversen: titel %q partial %v", title(g), g.Partial)
	}
	// The fresh snapshot is written back, not stale. The write follows the in-memory swap.
	eventually(t, "cache op schijf bijgewerkt", func() bool {
		disk, ok := readCache(path, testCfg, "")
		return ok && title(disk) == "vers"
	})
}

func TestStoreFirstGetWaitsForPartialOnly(t *testing.T) {
	release := make(chan struct{})
	s := &Store{cfg: testCfg, cachePath: filepath.Join(t.TempDir(), "snapshot.json"), loader: func(_ context.Context, _ Config, publish func(*Snapshot)) (*Snapshot, error) {
		publish(partialOf("deels"))
		<-release
		return testSnap("compleet"), nil
	}}
	done := make(chan *Snapshot)
	go func() { g, _ := s.Get(false); done <- g }()
	select {
	case g := <-done:
		if title(g) != "deels" || !g.Partial {
			t.Fatalf("eerste Get: %q partial %v", title(g), g.Partial)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Get wacht op de volledige load in plaats van de partial snapshot")
	}
	g, _ := s.Get(false)
	if !g.Partial {
		t.Error("tijdens de load moet Get de partial snapshot geven")
	}
	close(release)
	eventually(t, "volledige snapshot", func() bool { g, _ := s.Get(false); return !g.Partial })
	if g, _ := s.Get(false); title(g) != "compleet" {
		t.Errorf("titel %q", title(g))
	}
}

func TestStorePartialDoesNotReplaceCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	writeCache(path, testSnap("uit de cache"))
	release := make(chan struct{})
	published := make(chan struct{})
	s := &Store{cfg: testCfg, cachePath: path, loader: func(_ context.Context, _ Config, publish func(*Snapshot)) (*Snapshot, error) {
		publish(partialOf("deels"))
		close(published)
		<-release
		return testSnap("vers"), nil
	}}
	s.Get(false)
	<-published
	if g, _ := s.Get(false); title(g) != "uit de cache" {
		t.Errorf("partial verving de rijkere cache: %q", title(g))
	}
	close(release)
	eventually(t, "vers", func() bool { g, _ := s.Get(false); return title(g) == "vers" })
}

func TestStoreForceWaitsForFull(t *testing.T) {
	var calls atomic.Int32
	s := &Store{cfg: testCfg, cachePath: filepath.Join(t.TempDir(), "snapshot.json"), loader: func(_ context.Context, _ Config, publish func(*Snapshot)) (*Snapshot, error) {
		n := calls.Add(1)
		publish(partialOf("deels"))
		time.Sleep(50 * time.Millisecond)
		if n == 1 {
			return testSnap("eerste"), nil
		}
		return testSnap("tweede"), nil
	}}
	g, err := s.Get(true)
	if err != nil || title(g) != "eerste" || g.Partial {
		t.Fatalf("force gaf %v %v", g, err)
	}
	g, _ = s.Get(true)
	if title(g) != "tweede" {
		t.Errorf("tweede force gaf %q", title(g))
	}
}

func TestStoreForceJoinsTheRunningFullLoad(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	s := &Store{cfg: testCfg, cachePath: filepath.Join(t.TempDir(), "snapshot.json"), loader: func(context.Context, Config, func(*Snapshot)) (*Snapshot, error) {
		calls.Add(1)
		<-release
		return testSnap("vol"), nil
	}}
	s.Request(laneFull, false) // the hourly load
	eventually(t, "load gestart", func() bool { return calls.Load() == 1 })
	done := make(chan *Snapshot)
	go func() { g, _ := s.Get(true); done <- g }() // Full refresh while it runs
	time.Sleep(50 * time.Millisecond)
	close(release)
	if g := <-done; title(g) != "vol" {
		t.Fatalf("force gaf %q", title(g))
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d full loads; Full refresh tijdens een load moet aansluiten, niet een tweede starten", n)
	}
}

func TestStoreFailedRefreshKeepsSnapshotAndWarns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	writeCache(path, testSnap("uit de cache"))
	s := &Store{cfg: testCfg, cachePath: path, loader: func(context.Context, Config, func(*Snapshot)) (*Snapshot, error) {
		return nil, errors.New("glab stuk")
	}}
	s.Get(false)
	eventually(t, "fout in de status", func() bool { return s.Status().LoadError != "" })
	g, err := s.Get(false)
	if err != nil || title(g) != "uit de cache" {
		t.Errorf("oude data moet blijven: %v %v", g, err)
	}
	if st := s.Status(); st.LoadError != "glab stuk" || st.ErrorAt == "" || st.Loading != "" {
		t.Errorf("status %+v", st)
	}
}

func TestStoreFirstLoadErrorIsReturned(t *testing.T) {
	s := &Store{cfg: testCfg, cachePath: filepath.Join(t.TempDir(), "snapshot.json"), loader: func(context.Context, Config, func(*Snapshot)) (*Snapshot, error) {
		return nil, errors.New("glab login")
	}}
	if _, err := s.Get(false); err == nil || err.Error() != "glab login" {
		t.Errorf("err = %v", err)
	}
}

func TestKeepFreshCarriesNewerMRsOver(t *testing.T) {
	s := &Store{cfg: testCfg, touched: map[string]time.Time{}}
	started := time.Now()
	s.snap = testSnap("na schrijven") // what Fresh put in memory after `started`
	s.touched["b!1"] = started.Add(time.Second)
	next := testSnap("gelezen voor het schrijven")
	s.keepNewerLocked(next, started)
	if title(next) != "na schrijven" {
		t.Errorf("Fresh-MR niet behouden: %q", title(next))
	}
	// A load that started after the write already has the data.
	s.touched["b!1"] = started.Add(-time.Second)
	next = testSnap("nieuwe load")
	s.keepNewerLocked(next, started)
	if title(next) != "nieuwe load" || len(s.touched) != 0 {
		t.Errorf("oude touch moet vervallen: %q %v", title(next), s.touched)
	}
}

func TestMergedWindowsCoverTheRange(t *testing.T) {
	now := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	w := mergedWindows(now, 30, 4)
	if len(w) != 4 || w[3][1] != nil {
		t.Fatalf("windows: %v", w)
	}
	for i := 1; i < len(w); i++ {
		if w[i][0] != w[i-1][1] {
			t.Errorf("gat tussen venster %d en %d: %v %v", i-1, i, w[i-1][1], w[i][0])
		}
	}
	if len(mergedWindows(now, 3, 4)) != 1 || len(mergedWindows(now, 0, 4)) != 1 {
		t.Error("korte periodes krijgen één venster")
	}
}

// TestTimingRealGitLab prints per-query timings of one real, read-only load. Run it by hand:
// MRDASH_TIMING=1 go test -run TestTimingRealGitLab -v .
func TestTimingRealGitLab(t *testing.T) {
	if os.Getenv("MRDASH_TIMING") == "" {
		t.Skip("alleen met MRDASH_TIMING=1 (praat met het echte GitLab, alleen lezen)")
	}
	start := time.Now()
	cfg, _ := loadConfig()
	_, err := load(context.Background(), cfg, func(*Snapshot) { t.Logf("partial na %v", time.Since(start).Round(time.Millisecond)) })
	t.Logf("volledig na %v, err=%v", time.Since(start).Round(time.Millisecond), err)
}
