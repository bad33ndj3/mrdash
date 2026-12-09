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

// A check compares every open MR with GitLab and re-reads only the ones that differ. It is one
// GraphQL request per batch of projects (all projects aliased in it: p0, p1, ...) with a
// fingerprint per open MR, plus one request per MR that changed. It sees everything that matters
// for the page, also what does not bump updatedAt: a pipeline that moves on, merge status after
// another merge, a resolved thread, an MR that got merged or closed. ~2-7 s for ~100 open MRs.

// fpFields are the fields whose change matters for the page (see fpOf).
const fpFields = `iid updatedAt draft approved detailedMergeStatus autoMergeEnabled resolvableDiscussionsCount resolvedDiscussionsCount headPipeline{id status} mergeTrainCar{status} author{username}`

// fpOf is the fingerprint of an MR, from a check node or from the full fields (same JSON names).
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

// checkQuery asks for the open MRs of n projects in one request: $p0..$p<n-1>.
func checkQuery(n int) string {
	var vars, parts []string
	for i := range n {
		vars = append(vars, fmt.Sprintf("$p%d: ID!", i))
		parts = append(parts, fmt.Sprintf("p%d: project(fullPath: $p%d) { open: mergeRequests(state: opened, first: 100) { count nodes { %s } } }", i, i, fpFields))
	}
	return "query(" + strings.Join(vars, ", ") + ") { " + strings.Join(parts, " ") + " }"
}

type checkProject struct {
	Open struct {
		Count int     `json:"count"`
		Nodes []gqlMR `json:"nodes"`
	} `json:"open"`
}

// GitLab refuses a query above 250 complexity points. Measured on gitlab.com (December 2026):
// 43 points per project.
const (
	maxComplexity = 250
	checkCost     = 43
)

// checkBatchSize is how many projects fit in one request, with ~10% to spare.
func checkBatchSize() int { return max(1, maxComplexity*9/10/checkCost) }

func isComplexityErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "complexity")
}

// fetchCheck asks for the projects in as few requests as GitLab's complexity limit allows. When
// GitLab still says the query is too complex (more fields, a changed limit), it halves the batch
// and asks again, down to one project per request.
func fetchCheck(ctx context.Context, projects []string) (map[string]*checkProject, error) {
	out := map[string]*checkProject{}
	size := checkBatchSize()
	for rest := projects; len(rest) > 0; {
		batch := rest[:min(size, len(rest))]
		got, err := fetchCheckBatch(ctx, batch)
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

func fetchCheckBatch(ctx context.Context, projects []string) (map[string]*checkProject, error) {
	vars := map[string]any{}
	for i, p := range projects {
		vars[fmt.Sprintf("p%d", i)] = p
	}
	raw := map[string]*checkProject{}
	if err := gql(ctx, checkQuery(len(projects)), vars, &raw); err != nil {
		return nil, fmt.Errorf("check: %w", err)
	}
	out := map[string]*checkProject{}
	for i, p := range projects {
		if r := raw[fmt.Sprintf("p%d", i)]; r != nil {
			out[p] = r
		}
	}
	return out, nil
}

// maxRefetch: more changed MRs than this in one check, and a full load is cheaper. A re-read costs
// 1-2 requests; a full load costs ~7 per project (open list and chunks, 4 merged windows, notes,
// threads), so ~140 for 20 projects. 40 keeps a page that comes back after hours on a check.
const maxRefetch = 40

// errNeedsFull: the check cannot answer (no full snapshot yet, more than one page of open MRs,
// too many changes); the full lane must.
var errNeedsFull = errors.New("needs a full load")

// check runs one check against the current snapshot. It returns errNeedsFull when only a full
// load can answer.
func (s *Store) check(ctx context.Context, started time.Time) error {
	s.mu.Lock()
	snap := s.snap
	s.mu.Unlock()
	if snap == nil || snap.Partial {
		return errNeedsFull
	}
	res, err := fetchCheck(ctx, s.cfg.Projects)
	if err != nil {
		return err
	}
	refetch, tooMany := diffCheck(snap, res)
	if tooMany || len(refetch) > maxRefetch {
		return errNeedsFull
	}
	got := s.refetch(ctx, refetch)
	if err := ctx.Err(); err != nil {
		return err // stopped halfway: the snapshot does not count as checked
	}
	failed, changed := s.applyCheck(got, started)
	if changed != nil {
		s.saveCache(changed) // the next start shows this, not the last full load
	}
	if timingOn() {
		fmt.Fprintf(os.Stderr, "timing check %dms, %d re-read, %d failed\n", time.Since(started).Milliseconds(), len(refetch), failed)
	}
	if failed > 0 {
		return fmt.Errorf("could not read %d of %d changed MRs", failed, len(refetch))
	}
	return nil
}

type mrID struct{ project, iid string }

// diffCheck decides which MRs to read again: a new open MR, one whose fingerprint differs from
// ours, and an open MR of ours that left the open list (merged, closed or deleted).
// tooMany: a project has more open MRs than one page.
func diffCheck(snap *Snapshot, res map[string]*checkProject) (refetch []mrID, tooMany bool) {
	want := map[mrID]bool{}
	for project, r := range res {
		if r.Open.Count > len(r.Open.Nodes) {
			return nil, true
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
	at     time.Time // when the read started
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
			out[i] = refetched{id: id, users: map[string]User{}, at: time.Now()}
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

// applyCheck puts the re-read MRs into a copy of the current snapshot, re-reads the local topics
// and rebuilds the views. Only a check without failed reads moves GeneratedAt (the "checked" time)
// to started. It returns the number of failed reads, and the new snapshot when an MR changed.
func (s *Store) applyCheck(got []refetched, started time.Time) (failed int, changedSnap *Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snap
	next := *cur
	next.MRs, next.Users = maps.Clone(cur.MRs), maps.Clone(cur.Users)
	var changed []string
	for _, r := range got {
		if r.failed {
			failed++
			continue
		}
		maps.Copy(next.Users, r.users)
		ref := shortName(r.id.project) + "!" + r.id.iid
		if t, ok := s.touched[ref]; ok && t.After(r.at) {
			continue // a write re-read it after this read started: that copy is newer
		}
		s.touchLocked(ref, r.at) // a full load that started before this read must not undo it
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
	changed = append(changed, syncTopics(&next)...)
	if failed == 0 {
		next.GeneratedAt = laterTime(next.GeneratedAt, started.Format(time.RFC3339))
	}
	if len(changed) > 0 {
		next.Views = buildViews(&next)
	}
	s.snap = &next
	slices.Sort(changed)
	s.notifyLocked(slices.Compact(changed), true)
	if len(changed) > 0 {
		changedSnap = &next
	}
	return failed, changedSnap
}

// syncTopics copies the MRs whose topic in topics.json differs (the CLI may have changed it) and
// returns their refs. On a read error the page keeps the old topics.
func syncTopics(snap *Snapshot) []string {
	topicsMu.Lock()
	topics, _, err := readTopics()
	topicsMu.Unlock()
	if err != nil {
		return nil
	}
	var changed []string
	for ref, m := range snap.MRs {
		if t := topics[topicKey(m)]; t != m.Topic {
			c := *m
			c.Topic = t
			snap.MRs[ref] = &c
			changed = append(changed, ref)
		}
	}
	return changed
}

// laterTime returns the later of two RFC 3339 times ("" counts as earliest).
func laterTime(a, b string) string {
	ta, ea := time.Parse(time.RFC3339, a)
	tb, eb := time.Parse(time.RFC3339, b)
	if ea != nil || (eb == nil && tb.After(ta)) {
		return b
	}
	return a
}
