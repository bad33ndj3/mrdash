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
	Me string `json:"me"`
	// GeneratedAt: every open MR matched GitLab at this time (the last check or full load that
	// worked). For a snapshot from the disk cache, that was earlier.
	GeneratedAt string          `json:"generatedAt"`
	LoadedAt    string          `json:"loadedAt"` // start of the full load this snapshot comes from
	Projects    []string        `json:"projects"`
	MergedDays  int             `json:"mergedDays"`
	MRs         map[string]*MR  `json:"mrs"`
	Users       map[string]User `json:"users"`
	Views       Views           `json:"views"`
	Warnings    []string        `json:"warnings"`
	// Partial: only the open MRs are in; topics, history, threads and merged MRs follow.
	Partial bool `json:"partial"`
	// Sync: what runs now and how the last check and full load went. Only in /api/data answers.
	Sync *SyncStatus `json:"sync,omitempty"`
}

// Loader reads a snapshot from GitLab. It calls publish once with a Partial snapshot as soon as
// the open MRs are in, and returns the full one. Tests replace it.
type Loader func(ctx context.Context, cfg Config, publish func(*Snapshot)) (*Snapshot, error)

type Store struct {
	cfg       Config
	cachePath string                                             // "" means the default (see cachePath())
	loader    Loader                                             // nil means load
	checker   func(ctx context.Context, started time.Time) error // nil means s.check; tests replace it

	mu         sync.Mutex
	snap       *Snapshot
	cacheTried bool
	checks     lane                    // see sync.go
	full       lane                    // see sync.go
	touched    map[string]time.Time    // refs re-read on their own (Fresh, a check), with the time of the read
	changed    chan struct{}           // closed (and replaced) whenever s.snap or a lane changes
	subs       map[chan event]struct{} // pages listening on /api/events
	live       bool                    // serve: the poller keeps the data fresh, Get never loads by age
}

// ttl: without serve (the CLI), a snapshot older than this is read again in the background.
const ttl = 60 * time.Second

// Get returns the newest snapshot without waiting for GitLab: the memory one, else the disk
// cache, else the partial one of the full load that runs. Only the very first call without any
// cache waits, until the open MRs are in. force waits for a full load (one that runs counts).
func (s *Store) Get(force bool) (*Snapshot, error) {
	if force {
		if err := s.Wait(context.Background(), laneFull, true); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.snap, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap == nil && !s.cacheTried {
		s.cacheTried = true
		if c, ok := readCache(s.cacheFile(), s.cfg, knownUser()); ok {
			applyTopics(c, false)
			c.Views = buildViews(c)
			s.snap = c
		}
	}
	if s.snap == nil || (!s.live && !s.full.running && time.Since(s.full.lastStart) > ttl) {
		s.requestLocked(laneFull, false)
	}
	for s.snap == nil {
		if !s.full.active {
			if s.full.err != nil {
				return nil, s.full.err
			}
			return nil, errors.New("no data")
		}
		s.waitLocked()
	}
	return s.snap, nil
}

// waitLocked waits until s.snap or a lane changes. It unlocks s.mu meanwhile.
func (s *Store) waitLocked() {
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	ch := s.changed
	s.mu.Unlock()
	<-ch
	s.mu.Lock()
}

func (s *Store) cacheFile() string {
	if s.cachePath != "" {
		return s.cachePath
	}
	return cachePath()
}

// touchLocked records that ref was re-read on its own at the given time.
func (s *Store) touchLocked(ref string, at time.Time) {
	if s.touched == nil {
		s.touched = map[string]time.Time{}
	}
	if at.After(s.touched[ref]) {
		s.touched[ref] = at
	}
}

// keepNewerLocked carries what was re-read after a full load started over into its snapshot next:
// the load may have read those MRs before the change that Fresh or a check saw. The checked time
// stays the newest: a check during the load compared every open MR, and re-read what differed.
func (s *Store) keepNewerLocked(next *Snapshot, started time.Time) {
	if s.snap == nil {
		return
	}
	changed := false
	for ref, at := range s.touched {
		if !at.After(started) {
			delete(s.touched, ref)
			continue
		}
		if m, ok := s.snap.MRs[ref]; ok {
			next.MRs[ref] = m
		} else {
			delete(next.MRs, ref)
		}
		changed = true
	}
	if changed {
		for k, u := range s.snap.Users {
			if _, ok := next.Users[k]; !ok {
				next.Users[k] = u
			}
		}
		next.Views = buildViews(next)
	}
	if !s.snap.Partial {
		next.GeneratedAt = laterTime(next.GeneratedAt, s.snap.GeneratedAt)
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
	at := time.Now()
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
	s.touchLocked(m.Ref, at)
	s.notifyLocked([]string{m.Ref}, true)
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
func load(ctx context.Context, cfg Config, publish func(*Snapshot)) (*Snapshot, error) {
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
			r.open, r.err = fetchOpen(ctx, p, run)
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
		fetchRest(ctx, cfg, r, run, &wg)
	}
	wg.Wait()
	full, err := assemble(cfg, me, when, results, false)
	if timingOn() {
		fmt.Fprintf(os.Stderr, "timing FULL snapshot at %dms\n", time.Since(started).Milliseconds())
	}
	return full, err
}

// fetchOpen lists the open MRs (light), then reads their full fields in parallel chunks.
func fetchOpen(ctx context.Context, project string, run func(string, func())) ([]gqlMR, error) {
	var list []gqlMR
	var err error
	run("open-list "+shortName(project), func() { list, err = fetchMRs(ctx, project, openIIDsQuery, 100, nil) })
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
			run(fmt.Sprintf("open-chunk %s %d/%d", shortName(project), i+1, len(chunks)), func() { out[i], errs[i] = fetchOpenChunk(ctx, project, c) })
		}()
	}
	wg.Wait()
	return slices.Concat(out...), errors.Join(errs...)
}

// fetchRest starts the phase 2 queries of one project: notes, threads and merged windows.
func fetchRest(ctx context.Context, cfg Config, r *projectData, run func(string, func()), wg *sync.WaitGroup) {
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
			got, err := fetchMRs(ctx, r.project, mergedMRsQuery, 50, map[string]any{"since": w[0], "before": w[1]})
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
			notes, err := fetchNotes(ctx, r.project, chunk)
			mu.Lock()
			maps.Copy(r.notes, notes)
			mu.Unlock()
			return err
		})
	}
	for chunk := range slices.Chunk(threadIIDs, 10) { // 10 iids per call fits GitLab's complexity limit
		task("threads", func() error {
			th, err := fetchThreads(ctx, r.project, chunk)
			mu.Lock()
			maps.Copy(r.threads, th)
			mu.Unlock()
			return err
		})
	}
}

// assemble builds a snapshot from what was read so far. partial: only the open MRs.
func assemble(cfg Config, me, when string, results []*projectData, partial bool) (*Snapshot, error) {
	snap := &Snapshot{Me: me, GeneratedAt: when, LoadedAt: when, Projects: cfg.Projects, MergedDays: cfg.MergedDays, Partial: partial,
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
