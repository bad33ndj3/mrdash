package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Incremental refresh, in three kinds of poll. Each is one GraphQL request with all projects
// aliased in it (p0, p1, ...); only MRs that really changed are then read again in full.
//   - pollChanged (every 30 s, ~0.5 s): the MRs updated since the last poll. Cheap.
//   - pollBusy (every 10 s): the fingerprint of MRs with a running pipeline or in the merge train;
//     a pipeline that moves on does not bump updatedAt.
//   - pollSweep (every 5 min, ~2-3 s for 130 MRs): the fingerprint of every open MR, for what
//     updatedAt misses (merge status after another merge, a resolved thread), and MRs that left
//     the open list (merged or closed). The Refresh button and the CLI also run a sweep: a click must
//     show what GitLab says now, not only what bumped updatedAt.
// A full load only runs at start without a usable cache, every fullEvery (merged MRs), or on
// a manual "Full refresh".

type pollKind int

const (
	pollChanged pollKind = iota
	pollBusy
	pollSweep
)

func (k pollKind) String() string { return [...]string{"changed", "busy", "sweep"}[k] }

// fpFields are the fields whose change matters for the page (see fpOf).
const fpFields = `iid updatedAt draft approved detailedMergeStatus autoMergeEnabled resolvableDiscussionsCount resolvedDiscussionsCount headPipeline{id status} mergeTrainCar{status} author{username}`

// fpOf is the fingerprint of an MR, from a poll node or from the full fields (same JSON names).
func fpOf(g gqlMR) string {
	pipe, car := "", ""
	if g.HeadPipeline != nil {
		pipe = g.HeadPipeline.ID + ":" + g.HeadPipeline.Status
	}
	if g.MergeTrainCar != nil {
		car = g.MergeTrainCar.Status
	}
	return fmt.Sprintf("%s|%t|%t|%s|%t|%d|%d|%s|%s", g.UpdatedAt, g.Draft, g.Approved, g.DetailedMergeStatus,
		g.AutoMergeEnabled, g.ResolvableDiscussions, g.ResolvedDiscussions, pipe, car)
}

const changedPart = `changed: mergeRequests(updatedAfter: $since, first: 50) { count nodes { iid state updatedAt author{username} } }`

// pollQuery asks for n projects in one request: $p0..$p<n-1>.
func pollQuery(n int, kind pollKind) string {
	var vars, parts []string
	if kind == pollChanged {
		vars = append(vars, "$since: Time")
	}
	for i := range n {
		vars = append(vars, fmt.Sprintf("$p%d: ID!", i))
		var body string
		switch kind {
		case pollChanged:
			body = changedPart
		case pollBusy:
			vars = append(vars, fmt.Sprintf("$i%d: [String!]", i))
			body = fmt.Sprintf("open: mergeRequests(iids: $i%d, first: 50) { count nodes { %s } }", i, fpFields)
		case pollSweep:
			body = fmt.Sprintf("open: mergeRequests(state: opened, first: 100) { count nodes { %s } }", fpFields)
		}
		parts = append(parts, fmt.Sprintf("p%d: project(fullPath: $p%d) { %s }", i, i, body))
	}
	return "query(" + strings.Join(vars, ", ") + ") { " + strings.Join(parts, " ") + " }"
}

type pollProject struct {
	Open struct {
		Count int     `json:"count"`
		Nodes []gqlMR `json:"nodes"`
	} `json:"open"`
	Changed struct {
		Count int     `json:"count"`
		Nodes []gqlMR `json:"nodes"` // iid, state, updatedAt, author
	} `json:"changed"`
}

// GitLab refuses a query above 250 complexity points. Measured per project on gitlab.com
// (December 2026): changed 14, sweep 43, busy 74 (the iids argument costs more than state).
const maxComplexity = 250

var pollCost = map[pollKind]int{pollChanged: 14, pollBusy: 74, pollSweep: 43}

// pollBatchSize is how many projects fit in one request, with ~10% to spare.
func pollBatchSize(kind pollKind) int { return max(1, maxComplexity*9/10/pollCost[kind]) }

func isComplexityErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "complexity")
}

// fetchPoll asks for the projects in as few requests as GitLab's complexity limit allows. When
// GitLab still says the query is too complex (more fields, a changed limit), it halves the batch
// and asks again, down to one project per request.
func fetchPoll(ctx context.Context, projects []string, kind pollKind, since time.Time, iids map[string][]string) (map[string]*pollProject, error) {
	out := map[string]*pollProject{}
	size := pollBatchSize(kind)
	for rest := projects; len(rest) > 0; {
		batch := rest[:min(size, len(rest))]
		got, err := fetchPollBatch(ctx, batch, kind, since, iids)
		if isComplexityErr(err) && size > 1 {
			size /= 2
			continue
		}
		if err != nil {
			return nil, err
		}
		maps.Copy(out, got)
		rest = rest[len(batch):]
	}
	return out, nil
}

func fetchPollBatch(ctx context.Context, projects []string, kind pollKind, since time.Time, iids map[string][]string) (map[string]*pollProject, error) {
	vars := map[string]any{}
	var asked []string
	for _, p := range projects {
		if kind == pollBusy && len(iids[p]) == 0 {
			continue
		}
		i := len(asked)
		vars[fmt.Sprintf("p%d", i)] = p
		if kind == pollBusy {
			vars[fmt.Sprintf("i%d", i)] = iids[p]
		}
		asked = append(asked, p)
	}
	if len(asked) == 0 {
		return map[string]*pollProject{}, nil
	}
	if kind == pollChanged {
		vars["since"] = since.UTC().Format(time.RFC3339)
	}
	raw := map[string]*pollProject{}
	if err := gql(ctx, pollQuery(len(asked), kind), vars, &raw); err != nil {
		return nil, fmt.Errorf("poll: %w", err)
	}
	out := map[string]*pollProject{}
	for i, p := range asked {
		if r := raw[fmt.Sprintf("p%d", i)]; r != nil {
			out[p] = r
		}
	}
	return out, nil
}

// ---- poller ----

func envSeconds(name string, def time.Duration) time.Duration {
	if v, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil && v > 0 {
		return time.Duration(v * float64(time.Second))
	}
	return def
}

var (
	pollEvery  = envSeconds("MRDASH_POLL_SECONDS", 30*time.Second)
	fastEvery  = envSeconds("MRDASH_FAST_POLL_SECONDS", 10*time.Second)
	sweepEvery = envSeconds("MRDASH_SWEEP_SECONDS", 5*time.Minute)
	fullEvery  = envSeconds("MRDASH_FULL_SECONDS", time.Hour)
)

// pollMargin covers clock skew between GitLab and this machine for updatedAfter.
const pollMargin = 2 * time.Minute

// maxRefetch: more changed MRs than this in one poll, and a full load is cheaper.
const maxRefetch = 15

type pollState struct {
	mu        sync.Mutex   // one poll at a time
	lastPoll  atomic.Int64 // unix nano: start of the last full poll that landed
	lastFast  atomic.Int64
	lastSweep atomic.Int64
	lastFull  atomic.Int64
	due       atomic.Bool // a page came back: poll now
	kick      chan struct{}
	bgCancel  context.CancelFunc // stops the running background poll; guarded by Store.mu
}

func stamp(a *atomic.Int64) time.Time {
	if n := a.Load(); n != 0 {
		return time.Unix(0, n)
	}
	return time.Time{}
}

// Poll runs one poll of the given kind now (also used by /api/data, see serve). It returns the
// refs it changed. Without a full snapshot it does nothing. An interactive ctx (the Refresh button,
// the CLI) stops a background poll that waits for the rate limiter, and goes first.
func (s *Store) Poll(ctx context.Context, kind pollKind) ([]string, error) {
	if isInteractive(ctx) {
		s.mu.Lock()
		if c := s.poll.bgCancel; c != nil {
			c()
		}
		s.mu.Unlock()
	}
	s.poll.mu.Lock()
	defer s.poll.mu.Unlock()
	s.mu.Lock()
	snap := s.snap
	s.mu.Unlock()
	if snap == nil || snap.Partial {
		return nil, nil
	}
	started := time.Now()
	since := stamp(&s.poll.lastPoll)
	if since.IsZero() {
		since, _ = time.Parse(time.RFC3339, snap.GeneratedAt)
	}
	var iids map[string][]string
	if kind == pollBusy {
		if iids = busyIIDs(snap); len(iids) == 0 {
			s.poll.lastFast.Store(started.UnixNano())
			return nil, nil
		}
	}
	res, err := fetchPoll(ctx, s.cfg.Projects, kind, since.Add(-pollMargin), iids)
	if err != nil {
		return nil, err
	}
	refetch, tooMany := diffPoll(snap, res, kind)
	if tooMany && kind == pollChanged {
		s.poll.mu.Unlock()
		defer s.poll.mu.Lock()
		return s.Poll(ctx, pollSweep) // more changes than one page: look at every open MR instead
	}
	if tooMany || len(refetch) > maxRefetch {
		_, err := s.runLoad()
		for _, a := range []*atomic.Int64{&s.poll.lastPoll, &s.poll.lastSweep, &s.poll.lastFull} {
			a.Store(started.UnixNano())
		}
		return nil, err
	}
	got := s.refetch(ctx, refetch)
	if err := ctx.Err(); err != nil {
		return nil, err // stopped halfway: the snapshot does not count as polled
	}
	changed := s.applyPoll(got, started, kind != pollBusy)
	switch kind {
	case pollBusy:
		s.poll.lastFast.Store(started.UnixNano())
	case pollSweep:
		s.poll.lastSweep.Store(started.UnixNano())
		fallthrough
	default:
		s.poll.lastPoll.Store(started.UnixNano())
		s.poll.due.Store(false)
	}
	if timingOn() {
		fmt.Fprintf(os.Stderr, "timing poll %s %dms, %d re-read, %d changed\n", kind, time.Since(started).Milliseconds(), len(refetch), len(changed))
	}
	return changed, nil
}

// busyIIDs are the open MRs whose state moves without anyone touching them: a running pipeline,
// or a place in the merge train.
func busyIIDs(snap *Snapshot) map[string][]string {
	out := map[string][]string{}
	for _, m := range snap.MRs {
		if m.MergedAt != "" {
			continue
		}
		if m.Status.Key == "running" || m.Status.Key == "train" || m.Pipeline == "RUNNING" || m.Pipeline == "PENDING" || m.Pipeline == "CREATED" {
			out[m.Project] = append(out[m.Project], m.IID)
		}
	}
	for _, v := range out {
		slices.Sort(v)
	}
	return out
}

type mrID struct{ project, iid string }

// diffPoll decides which MRs to read again:
//   - changed list: a new MR, or one whose updatedAt differs from ours (also merged or closed ones);
//   - busy and sweep: a new or changed fingerprint;
//   - sweep: an open MR of ours that left the open list.
//
// tooMany: one page was not enough (more changes than the changed page, or more open MRs than the
// sweep page).
func diffPoll(snap *Snapshot, res map[string]*pollProject, kind pollKind) (refetch []mrID, tooMany bool) {
	want := map[mrID]bool{}
	for project, r := range res {
		if r.Changed.Count > len(r.Changed.Nodes) || (kind == pollSweep && r.Open.Count > len(r.Open.Nodes)) {
			return nil, true
		}
		for _, c := range r.Changed.Nodes {
			m := snap.MRs[shortName(project)+"!"+c.IID]
			if isBot(c.Author.Username) || (m == nil && c.State != "opened" && c.State != "merged") {
				continue
			}
			if m == nil || m.UpdatedAt != c.UpdatedAt {
				want[mrID{project, c.IID}] = true
			}
		}
		open := map[string]bool{}
		for _, g := range r.Open.Nodes {
			if isBot(g.Author.Username) {
				continue
			}
			open[g.IID] = true
			if m := snap.MRs[shortName(project)+"!"+g.IID]; m == nil || m.FP != fpOf(g) {
				want[mrID{project, g.IID}] = true
			}
		}
		if kind != pollSweep {
			continue
		}
		for _, m := range snap.MRs {
			if m.Project == project && m.MergedAt == "" && !open[m.IID] {
				want[mrID{project, m.IID}] = true
			}
		}
	}
	for id := range want {
		refetch = append(refetch, id)
	}
	slices.SortFunc(refetch, func(a, b mrID) int { return strings.Compare(a.project+"!"+a.iid, b.project+"!"+b.iid) })
	return refetch, false
}

type refetched struct {
	id     mrID
	m      *MR // nil: gone (closed, or merged too long ago)
	users  map[string]User
	failed bool
}

// refetch reads the given MRs in full, at most maxGlab at a time.
func (s *Store) refetch(ctx context.Context, ids []mrID) []refetched {
	out := make([]refetched, len(ids))
	sem := make(chan struct{}, maxGlab)
	var wg sync.WaitGroup
	cutoff := time.Now().AddDate(0, 0, -s.cfg.MergedDays).Format(time.RFC3339)
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = refetched{id: id, users: map[string]User{}}
			g, err := fetchOne(ctx, id.project, id.iid)
			if errors.Is(err, errNotFound) {
				return // deleted, or no longer visible: drop it
			}
			if err != nil {
				out[i].failed = true
				return
			}
			if g.State == "closed" || g.State == "locked" || isBot(g.Author.Username) || (g.MergedAt != nil && *g.MergedAt < cutoff) {
				return
			}
			m := buildMR(id.project, trainProjects[id.project], g, out[i].users)
			applyNotes(&m, append(g.Notes.Nodes, g.Comments.Nodes...))
			if m.OpenThreads > 0 && m.MergedAt == "" {
				if th, err := fetchThreads(ctx, id.project, []string{id.iid}); err == nil {
					m.Threads, _ = extractThreads(th[id.iid], out[i].users)
				}
			}
			out[i].m = &m
		}()
	}
	wg.Wait()
	return out
}

// applyPoll puts the re-read MRs into a copy of the current snapshot, re-reads the local topics and
// rebuilds the views. full: a complete poll, so the snapshot counts as fresh from started.
func (s *Store) applyPoll(got []refetched, started time.Time, full bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snap
	next := *cur
	next.MRs, next.Users = maps.Clone(cur.MRs), maps.Clone(cur.Users)
	var changed []string
	for _, r := range got {
		if r.failed {
			continue
		}
		maps.Copy(next.Users, r.users)
		ref := shortName(r.id.project) + "!" + r.id.iid
		if r.m == nil {
			if _, ok := next.MRs[ref]; ok {
				delete(next.MRs, ref)
				changed = append(changed, ref)
			}
			continue
		}
		next.MRs[ref] = r.m
		changed = append(changed, ref)
	}
	// Topics may have changed through the CLI: copy the MRs whose topic differs.
	topics := readTopicsQuiet()
	for ref, m := range next.MRs {
		if t := topics[topicKey(m)]; t != m.Topic {
			c := *m
			c.Topic = t
			next.MRs[ref] = &c
			changed = append(changed, ref)
		}
	}
	if full {
		next.GeneratedAt = started.Format(time.RFC3339)
		next.Stale = false
	}
	// A poll that worked clears the warning of one that failed.
	next.Warnings = slices.DeleteFunc(slices.Clone(next.Warnings), func(w string) bool { return strings.HasPrefix(w, warnRefresh) })
	if len(changed) > 0 {
		next.Views = buildViews(&next)
	}
	s.snap = &next
	slices.Sort(changed)
	changed = slices.Compact(changed)
	s.broadcastLocked()
	s.notifyLocked(changed)
	return changed
}

// readTopicsQuiet reads topics.json; on an error it returns nothing (the page keeps the old topics).
func readTopicsQuiet() Topics {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	t, _, err := readTopics()
	if err != nil {
		return Topics{}
	}
	return t
}

// RunPoller keeps the snapshot fresh while a page listens (see Subscribe). It stops with ctx.
func (s *Store) RunPoller(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.kickChan():
		}
		if s.listeners() == 0 {
			continue // nobody looks: no GitLab traffic
		}
		s.mu.Lock()
		snap, loading := s.snap, s.running > 0
		s.mu.Unlock()
		if snap == nil || loading {
			continue
		}
		now := time.Now()
		if s.poll.lastFull.Load() == 0 {
			s.poll.lastFull.Store(now.UnixNano()) // the start (cache or full load) counts as the first full
			if !snap.Stale {
				s.poll.lastSweep.Store(now.UnixNano()) // fresh from a full load: no sweep needed yet
			}
		}
		pctx, cancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.poll.bgCancel = cancel
		s.mu.Unlock()
		var err error
		switch {
		case now.Sub(stamp(&s.poll.lastFull)) >= fullEvery:
			s.poll.lastFull.Store(now.UnixNano())
			_, err = s.runLoad()
			s.poll.lastPoll.Store(now.UnixNano())
			s.poll.lastSweep.Store(now.UnixNano())
		case s.poll.lastSweep.Load() == 0 || s.poll.due.Load() || now.Sub(stamp(&s.poll.lastSweep)) >= sweepEvery:
			// Also the first poll after a start from the cache, and a page that comes back: while
			// nobody looked, nothing was polled, so compare every open MR.
			_, err = s.Poll(pctx, pollSweep)
		case now.Sub(stamp(&s.poll.lastPoll)) >= pollEvery:
			_, err = s.Poll(pctx, pollChanged)
		case now.Sub(stamp(&s.poll.lastFast)) >= fastEvery:
			_, err = s.Poll(pctx, pollBusy)
		}
		s.mu.Lock()
		s.poll.bgCancel = nil
		s.mu.Unlock()
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) { // a click stopped it: no warning
			s.warn(err)
		}
	}
}

func (s *Store) kickChan() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.poll.kick == nil {
		s.poll.kick = make(chan struct{}, 1)
	}
	return s.poll.kick
}

// Kick makes the poller look now (a page came back), unless it polled in the last few seconds.
func (s *Store) Kick() {
	if time.Since(stamp(&s.poll.lastPoll)) < 5*time.Second {
		return
	}
	s.poll.due.Store(true)
	select {
	case s.kickChan() <- struct{}{}:
	default:
	}
}

// warn shows a failed poll on the page, without dropping the data.
func (s *Store) warn(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap == nil {
		return
	}
	next := *s.snap
	next.Warnings = append(slices.DeleteFunc(slices.Clone(next.Warnings), func(w string) bool { return strings.HasPrefix(w, warnRefresh) }), warnRefresh+err.Error())
	s.snap = &next
	s.broadcastLocked()
	s.notifyLocked(nil)
}
