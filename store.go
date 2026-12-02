package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)


// splitList splits a comma-separated env value, dropping blanks and spaces.
func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

type Snapshot struct {
	Me          string          `json:"me"`
	GeneratedAt string          `json:"generatedAt"` // when the data was fetched; for a cached snapshot, that was earlier
	Projects    []string        `json:"projects"`
	MergedDays  int             `json:"mergedDays"`
	MRs         map[string]*MR  `json:"mrs"`
	Users       map[string]User `json:"users"`
	Views       Views           `json:"views"`
	Warnings    []string        `json:"warnings"`
	// Stale: read from the disk cache; a refresh is running or about to start.
	Stale bool `json:"stale"`
	// Partial: only the open MRs are in; topics, history, threads and merged MRs follow.
	Partial bool `json:"partial"`
}

// Loader reads a snapshot from GitLab. It calls publish once with a Partial snapshot as soon as
// the open MRs are in, and returns the full one. Tests replace it.
type Loader func(cfg Config, publish func(*Snapshot)) (*Snapshot, error)

type Store struct {
	cfg       Config
	cachePath string // "" means the default (see cachePath())
	loader    Loader // nil means load

	mu         sync.Mutex
	snap       *Snapshot
	cacheTried bool
	running    int       // loads in flight (background and forced)
	refreshing bool      // a background refresh is in flight
	lastTry    time.Time // start of the last load; the ttl counts from here
	lastErr    error
	gen        int                     // number of the newest load started
	installed  int                     // number of the load whose snapshot is in s.snap
	touched    map[string]time.Time    // refs re-read by Fresh; a load that started earlier must not overwrite them
	changed    chan struct{}           // closed (and replaced) whenever s.snap or s.running changes
	subs       map[chan event]struct{} // pages listening on /api/events
	live       bool                    // serve: the poller keeps the data fresh, Get never starts a full load by age
	poll       pollState
}

const ttl = 60 * time.Second

// Get returns the newest snapshot without waiting for GitLab: the memory one, else the disk
// cache (Stale), else the partial one of the load that is running. Only the very first call
// without any cache waits, until the open MRs are in. A snapshot older than ttl is refreshed in
// the background. force waits for a full, fresh load.
func (s *Store) Get(force bool) (*Snapshot, error) {
	if force {
		return s.runLoad()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap == nil && !s.cacheTried {
		s.cacheTried = true
		if c, ok := readCache(s.cacheFile(), s.cfg, knownUser()); ok {
			c.Stale = true
			applyTopics(c, false)
			c.Views = buildViews(c)
			s.snap = c
			// The poller catches up from the cache time; a cache older than a full period loads in full.
			if at, err := time.Parse(time.RFC3339, c.GeneratedAt); s.live && (err != nil || time.Since(at) > fullEvery) {
				s.startRefreshLocked()
			}
		}
	}
	if s.snap != nil && (s.live || time.Since(s.lastTry) <= ttl) {
		return s.snap, nil
	}
	s.startRefreshLocked()
	for s.snap == nil {
		if s.running == 0 {
			if s.lastErr == nil {
				return nil, errors.New("no data")
			}
			return nil, s.lastErr
		}
		if s.changed == nil {
			s.changed = make(chan struct{})
		}
		ch := s.changed
		s.mu.Unlock()
		<-ch
		s.mu.Lock()
	}
	return s.snap, nil
}

func (s *Store) cacheFile() string {
	if s.cachePath != "" {
		return s.cachePath
	}
	return cachePath()
}

func (s *Store) broadcastLocked() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}

// installedLocked tells the pages about a snapshot that a load put in place.
func (s *Store) installedLocked() { s.notifyLocked(nil) }

// startRefreshLocked starts one background load; lastTry and running are set before it returns,
// so callers that wait on the first snapshot cannot miss it.
func (s *Store) startRefreshLocked() {
	if s.refreshing {
		return
	}
	s.refreshing = true
	s.lastTry = time.Now() // not retried before ttl, also after a failure
	s.running++
	run := s.beginLocked()
	go func() {
		s.landed(run, s.doLoad(run))
		s.mu.Lock()
		s.refreshing = false
		s.mu.Unlock()
	}()
}

func (s *Store) beginLocked() (g loadRun) {
	s.gen++
	return loadRun{gen: s.gen, started: time.Now()}
}

type loadRun struct {
	gen     int
	started time.Time
}

type loadResult struct {
	snap *Snapshot
	err  error
}

// runLoad is the forced path: its own load, waited for, newer than any load that started before.
func (s *Store) runLoad() (*Snapshot, error) {
	s.mu.Lock()
	s.lastTry = time.Now()
	s.running++
	run := s.beginLocked()
	s.mu.Unlock()
	return s.landed(run, s.doLoad(run))
}

func (s *Store) doLoad(run loadRun) loadResult {
	loader := s.loader
	if loader == nil {
		loader = load
	}
	snap, err := loader(s.cfg, func(p *Snapshot) { s.install(p, run) })
	return loadResult{snap, err}
}

// landed installs the full snapshot (or records the failure) and writes the disk cache.
func (s *Store) landed(run loadRun, r loadResult) (*Snapshot, error) {
	s.mu.Lock()
	s.running--
	var snap, toCache *Snapshot
	err := r.err
	if err != nil {
		s.lastErr = err
		if s.snap != nil && run.gen >= s.installed {
			// Keep showing the old data, and say why it is not refreshing.
			next := *s.snap
			next.Warnings = append(slices.DeleteFunc(slices.Clone(next.Warnings), func(w string) bool { return strings.HasPrefix(w, warnRefresh) }), warnRefresh+err.Error())
			s.snap = &next
		}
	} else {
		snap = s.snap
		if s.installLocked(r.snap, run) {
			snap, toCache = s.snap, s.snap
		}
	}
	s.broadcastLocked()
	s.mu.Unlock()
	if toCache != nil {
		if err := writeCache(s.cacheFile(), toCache); err != nil && timingOn() {
			fmt.Fprintln(os.Stderr, "writing cache failed:", err)
		}
	}
	return snap, err
}

const warnRefresh = "Refresh failed: "

func (s *Store) install(snap *Snapshot, run loadRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.installLocked(snap, run)
	s.broadcastLocked()
}

// installLocked puts snap in place unless a newer load already did. A partial snapshot only
// goes in when there is nothing at all: the disk cache is richer (topics, threads) than it.
func (s *Store) installLocked(snap *Snapshot, run loadRun) bool {
	if run.gen < s.installed || (snap.Partial && s.snap != nil) {
		return false
	}
	if !snap.Partial {
		s.keepFreshLocked(snap, run.started)
		s.lastErr = nil
	}
	s.snap, s.installed = snap, run.gen
	s.installedLocked()
	return true
}

// keepFreshLocked carries MRs that Fresh re-read after this load started over into next: the
// load may have read them before the write that Fresh saw.
func (s *Store) keepFreshLocked(next *Snapshot, started time.Time) {
	changed := false
	for ref, at := range s.touched {
		if !at.After(started) {
			delete(s.touched, ref)
			continue
		}
		if m, ok := s.snap.MRs[ref]; s.snap != nil && ok {
			next.MRs[ref] = m
			changed = true
		}
	}
	if changed {
		for k, u := range s.snap.Users {
			if _, ok := next.Users[k]; !ok {
				next.Users[k] = u
			}
		}
		next.Views = buildViews(next)
	}
}

// Fresh re-reads one MR from GitLab and puts it in the current snapshot, so actions work on
// current reviewers and the page shows the result of a write without a full reload.
func (s *Store) Fresh(ref string) (*Snapshot, *MR, error) { return s.fresh(ref, true) }

// fresh re-reads one MR. Without threads it is one GitLab request: the threads of the snapshot
// stay, for the read just before a write (the re-read after it fetches them again).
func (s *Store) fresh(ref string, threads bool) (*Snapshot, *MR, error) {
	snap, err := s.Get(false)
	if err != nil {
		return nil, nil, err
	}
	old, err := resolve(snap, ref)
	if err != nil {
		return nil, nil, err
	}
	ctx := interactive(context.Background())
	g, err := fetchOne(ctx, old.Project, old.IID)
	if err != nil {
		return nil, nil, err
	}
	users := maps.Clone(snap.Users)
	m := buildMR(old.Project, trainProjects[old.Project], g, users)
	applyNotes(&m, append(g.Notes.Nodes, g.Comments.Nodes...))
	m.Topic = topicOf(&m)
	if !threads {
		m.Threads = old.Threads
	} else if m.OpenThreads > 0 {
		// A failed thread fetch only leaves the list empty; the write that triggered this already happened.
		if th, err := fetchThreads(ctx, old.Project, []string{old.IID}); err == nil {
			m.Threads, _ = extractThreads(th[old.IID], users)
		}
	}
	// Copy on write onto whatever snapshot is current now: pages being served keep reading the old one.
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snap
	next := *cur
	next.MRs, next.Users = maps.Clone(cur.MRs), maps.Clone(cur.Users)
	maps.Copy(next.Users, users)
	next.MRs[m.Ref] = &m
	next.Views = buildViews(&next)
	s.snap = &next
	if s.touched == nil {
		s.touched = map[string]time.Time{}
	}
	s.touched[m.Ref] = time.Now()
	s.notifyLocked([]string{m.Ref})
	return &next, &m, nil
}

// ---- load ----

const (
	maxGlab           = 8  // parallel glab processes
	openChunk         = 10 // open MRs per full-field query (see openIIDsQuery)
	mergedWindowCount = 4  // merged MRs are fetched in this many date windows, in parallel
)

func timingOn() bool { return os.Getenv("MRDASH_TIMING") != "" }

var userMu sync.Mutex
var userName string

// cachedUser reads the glab login once per process.
func cachedUser() (string, error) {
	userMu.Lock()
	defer userMu.Unlock()
	if userName == "" {
		u, err := currentUser()
		if err != nil {
			return "", err
		}
		userName = u
	}
	return userName, nil
}

// knownUser is the login if this process already read it, else "".
func knownUser() string {
	userMu.Lock()
	defer userMu.Unlock()
	return userName
}

type projectData struct {
	project string
	open    []gqlMR
	merged  []gqlMR
	notes   map[string][]gqlNote
	threads map[string]gqlDiscussions
	err     error // opening the MRs (phase 1)
	err2    error // notes, threads, merged MRs (phase 2)
}

// mergedWindows cuts the last `days` days into n windows of [after, before); the last one is open-ended.
func mergedWindows(now time.Time, days, n int) [][2]any {
	n = max(1, min(n, days/7))
	start := now.AddDate(0, 0, -days)
	step := now.Sub(start) / time.Duration(n)
	out := make([][2]any, n)
	for i := range n {
		out[i][0] = start.Add(step * time.Duration(i)).Format(time.RFC3339)
		if i < n-1 {
			out[i][1] = start.Add(step * time.Duration(i+1)).Format(time.RFC3339)
		}
	}
	return out
}

// load runs in two phases. Phase 1 reads the open MRs of all projects and publishes a Partial
// snapshot (statuses and views work without notes). Phase 2 reads notes, open threads and the
// merged MRs, all in parallel, and returns the full snapshot.
func load(cfg Config, publish func(*Snapshot)) (*Snapshot, error) {
	if len(cfg.Projects) == 0 {
		return nil, errNoProjects
	}
	started := time.Now()
	sem := make(chan struct{}, maxGlab)
	run := func(label string, f func()) {
		sem <- struct{}{}
		t := time.Now()
		f()
		<-sem
		if timingOn() {
			fmt.Fprintf(os.Stderr, "timing %-45s %6dms (at %dms)\n", label, time.Since(t).Milliseconds(), time.Since(started).Milliseconds())
		}
	}
	var me string
	var meErr error
	meDone := make(chan struct{})
	go func() {
		defer close(meDone)
		run("currentUser", func() { me, meErr = cachedUser() })
	}()

	results := make([]*projectData, len(cfg.Projects))
	var wg sync.WaitGroup
	for i, p := range cfg.Projects {
		r := &projectData{project: p, notes: map[string][]gqlNote{}, threads: map[string]gqlDiscussions{}}
		results[i] = r
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.open, r.err = fetchOpen(p, run)
		}()
	}
	wg.Wait()
	<-meDone
	if meErr != nil {
		return nil, fmt.Errorf("glab login: %w", meErr)
	}
	when := started.Format(time.RFC3339)
	partial, err := assemble(cfg, me, when, results, true)
	if err != nil {
		return nil, err
	}
	if timingOn() {
		fmt.Fprintf(os.Stderr, "timing PARTIAL snapshot at %dms (%d MRs)\n", time.Since(started).Milliseconds(), len(partial.MRs))
	}
	if publish != nil {
		publish(partial)
	}

	for _, r := range results {
		fetchRest(cfg, r, run, &wg)
	}
	wg.Wait()
	full, err := assemble(cfg, me, when, results, false)
	if timingOn() {
		fmt.Fprintf(os.Stderr, "timing FULL snapshot at %dms\n", time.Since(started).Milliseconds())
	}
	return full, err
}

// fetchOpen lists the open MRs (light), then reads their full fields in parallel chunks.
func fetchOpen(project string, run func(string, func())) ([]gqlMR, error) {
	var list []gqlMR
	var err error
	run("open-list "+shortName(project), func() { list, err = fetchMRs(project, openIIDsQuery, 100, nil) })
	if err != nil {
		return nil, err
	}
	var iids []string
	for _, m := range list {
		if !isBot(m.Author.Username) {
			iids = append(iids, m.IID)
		}
	}
	chunks := slices.Collect(slices.Chunk(iids, openChunk))
	out := make([][]gqlMR, len(chunks))
	errs := make([]error, len(chunks))
	var wg sync.WaitGroup
	for i, c := range chunks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run(fmt.Sprintf("open-chunk %s %d/%d", shortName(project), i+1, len(chunks)), func() { out[i], errs[i] = fetchOpenChunk(project, c) })
		}()
	}
	wg.Wait()
	return slices.Concat(out...), errors.Join(errs...)
}

// fetchRest starts the phase 2 queries of one project: notes, threads and merged windows.
func fetchRest(cfg Config, r *projectData, run func(string, func()), wg *sync.WaitGroup) {
	var mu sync.Mutex
	task := func(label string, f func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			run(label+" "+shortName(r.project), func() { err = f() })
			if err != nil {
				mu.Lock()
				r.err2 = errors.Join(r.err2, err)
				mu.Unlock()
			}
		}()
	}
	for i, w := range mergedWindows(time.Now(), cfg.MergedDays, mergedWindowCount) {
		task(fmt.Sprintf("merged %d", i+1), func() error {
			got, err := fetchMRs(r.project, mergedMRsQuery, 50, map[string]any{"since": w[0], "before": w[1]})
			mu.Lock()
			r.merged = append(r.merged, got...)
			mu.Unlock()
			return err
		})
	}
	if r.err != nil {
		return
	}
	var iids, threadIIDs []string
	for _, m := range r.open {
		if isBot(m.Author.Username) {
			continue
		}
		iids = append(iids, m.IID)
		if m.ResolvableDiscussions-m.ResolvedDiscussions > 0 {
			threadIIDs = append(threadIIDs, m.IID)
		}
	}
	for chunk := range slices.Chunk(iids, 25) {
		task("notes", func() error {
			notes, err := fetchNotes(r.project, chunk)
			mu.Lock()
			maps.Copy(r.notes, notes)
			mu.Unlock()
			return err
		})
	}
	for chunk := range slices.Chunk(threadIIDs, 10) { // 10 iids per call fits GitLab's complexity limit
		task("threads", func() error {
			th, err := fetchThreads(context.Background(), r.project, chunk)
			mu.Lock()
			maps.Copy(r.threads, th)
			mu.Unlock()
			return err
		})
	}
}

// assemble builds a snapshot from what was read so far. partial: only the open MRs.
func assemble(cfg Config, me, when string, results []*projectData, partial bool) (*Snapshot, error) {
	snap := &Snapshot{Me: me, GeneratedAt: when, Projects: cfg.Projects, MergedDays: cfg.MergedDays, Partial: partial,
		MRs: map[string]*MR{}, Users: map[string]User{}, Warnings: []string{}}
	for _, r := range results {
		if r.err != nil {
			snap.Warnings = append(snap.Warnings, warnText(r.project, r.err))
		}
		if r.err2 != nil && !partial {
			snap.Warnings = append(snap.Warnings, warnText(r.project, r.err2))
		}
		mrs := r.open
		if !partial {
			mrs = slices.Concat(r.open, r.merged)
		}
		for _, g := range mrs {
			if isBot(g.Author.Username) {
				continue
			}
			m := buildMR(r.project, trainProjects[r.project], g, snap.Users)
			if notes, ok := r.notes[g.IID]; ok {
				applyNotes(&m, notes)
			} else {
				applyNotes(&m, g.Notes.Nodes)
			}
			if d, ok := r.threads[g.IID]; ok {
				var truncated bool
				m.Threads, truncated = extractThreads(d, snap.Users)
				if truncated {
					snap.Warnings = append(snap.Warnings, m.Ref+": more than 100 discussions, not all threads shown")
				}
			}
			snap.MRs[m.Ref] = &m
		}
	}
	if len(snap.MRs) == 0 && len(snap.Warnings) > 0 {
		return nil, errors.New(strings.Join(snap.Warnings, "; "))
	}
	applyTopics(snap, !partial)
	snap.Views = buildViews(snap)
	return snap, nil
}
