package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pollNode(iid, updated, pipe string) gqlMR {
	g := gqlMR{IID: iid, UpdatedAt: updated}
	if pipe != "" {
		g.HeadPipeline = &struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}{"p" + iid, pipe}
	}
	return g
}

func TestPollQueryAliasesAllProjectsInOneRequest(t *testing.T) {
	ch := pollQuery(3, pollChanged)
	for _, want := range []string{"$since: Time", "$p2: ID!", "p0: project(fullPath: $p0)", "p2: project(fullPath: $p2)", "updatedAfter: $since"} {
		if !strings.Contains(ch, want) {
			t.Errorf("changed query misses %q", want)
		}
	}
	if strings.Contains(ch, "state: opened") || strings.Contains(ch, "detailedMergeStatus") {
		t.Errorf("the changed poll must stay cheap: %s", ch)
	}
	if sw := pollQuery(2, pollSweep); !strings.Contains(sw, "state: opened") || strings.Contains(sw, "updatedAfter") {
		t.Errorf("sweep: %s", sw)
	}
	if b := pollQuery(2, pollBusy); strings.Contains(b, "$since") || !strings.Contains(b, "iids: $i1") || strings.Contains(b, "changed:") {
		t.Errorf("busy: %s", b)
	}
}

type changedNode struct{ iid, state, updated, author string }

func pollRes(open []gqlMR, openCount int, changed ...changedNode) *pollProject {
	r := &pollProject{}
	r.Open.Nodes, r.Open.Count = open, openCount
	for _, c := range changed {
		r.Changed.Nodes = append(r.Changed.Nodes, gqlMR{IID: c.iid, State: c.state, UpdatedAt: c.updated, Author: gqlUser{Username: c.author}})
	}
	r.Changed.Count = len(r.Changed.Nodes)
	return r
}

func iidsOf(ids []mrID) string {
	var out []string
	for _, id := range ids {
		out = append(out, id.iid)
	}
	return strings.Join(out, ",")
}

func TestDiffPollReadsOnlyWhatChanged(t *testing.T) {
	const p = "g/api"
	same := pollNode("1", "t1", "SUCCESS")
	moved := pollNode("2", "t1", "RUNNING") // pipeline moved on: updatedAt did not change
	snap := &Snapshot{MRs: map[string]*MR{
		"api!1": {Ref: "api!1", Project: p, IID: "1", UpdatedAt: "t1", FP: fpOf(same)},
		"api!2": {Ref: "api!2", Project: p, IID: "2", UpdatedAt: "t1", FP: fpOf(pollNode("2", "t1", "PENDING"))},
		"api!3": {Ref: "api!3", Project: p, IID: "3", UpdatedAt: "t1", FP: "x"},                                   // left the open list
		"api!4": {Ref: "api!4", Project: p, IID: "4", UpdatedAt: "t1", MergedAt: "2026-11-01T00:00:00Z", FP: "y"}, // merged, stays
	}}

	// changed: only what updatedAt says; the margin repeats MR 1 with the same updatedAt.
	ch := pollRes(nil, 0, changedNode{"1", "opened", "t1", "me"}, changedNode{"3", "closed", "t9", "me"}, changedNode{"6", "opened", "t9", "me"},
		changedNode{"7", "opened", "t9", "service_account_bot"}, changedNode{"8", "closed", "t9", "me"})
	got, tooMany := diffPoll(snap, map[string]*pollProject{p: ch}, pollChanged)
	if tooMany || iidsOf(got) != "3,6" {
		t.Fatalf("changed: re-read %q (tooMany %t), want 3 (closed), 6 (new); not 1 (same), 7 (bot), 8 (closed, never seen)", iidsOf(got), tooMany)
	}

	sw := pollRes([]gqlMR{same, moved, pollNode("5", "t2", "")}, 3)
	if got, _ := diffPoll(snap, map[string]*pollProject{p: sw}, pollSweep); iidsOf(got) != "2,3,5" {
		t.Fatalf("sweep: re-read %q, want 2 (pipeline), 3 (gone from open), 5 (new)", iidsOf(got))
	}
	if got, _ := diffPoll(snap, map[string]*pollProject{p: pollRes([]gqlMR{same, moved}, 2)}, pollBusy); iidsOf(got) != "2" {
		t.Fatalf("busy: re-read %q, want 2 only (a busy check never drops MRs it did not ask for)", iidsOf(got))
	}

	sw.Open.Count = 101
	if _, tooMany := diffPoll(snap, map[string]*pollProject{p: sw}, pollSweep); !tooMany {
		t.Fatal("more open MRs than one page must ask for a full load")
	}
	ch.Changed.Count = 51
	if _, tooMany := diffPoll(snap, map[string]*pollProject{p: ch}, pollChanged); !tooMany {
		t.Fatal("more changes than one page must ask for a sweep")
	}
}

func TestBusyIIDsAreRunningPipelinesAndTrains(t *testing.T) {
	snap := &Snapshot{MRs: map[string]*MR{
		"a!1": {Project: "a", IID: "1", Pipeline: "RUNNING"},
		"a!2": {Project: "a", IID: "2", Status: Status{Key: "train"}},
		"a!3": {Project: "a", IID: "3", Pipeline: "SUCCESS"},
		"a!4": {Project: "a", IID: "4", Pipeline: "RUNNING", MergedAt: "x"},
	}}
	if got := busyIIDs(snap); strings.Join(got["a"], ",") != "1,2" || len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}

// GitLab's limit is 250 complexity points per query. With the measured cost per project, no batch
// may come near it.
func TestPollBatchesStayUnderGitLabComplexity(t *testing.T) {
	for _, kind := range []pollKind{pollChanged, pollBusy, pollSweep} {
		n := pollBatchSize(kind)
		if got := n * pollCost[kind]; got > maxComplexity*9/10 || n < 1 {
			t.Errorf("%s: %d projects cost %d", kind, n, got)
		}
		if aliases := strings.Count(pollQuery(n, kind), ": project(fullPath:"); aliases != n {
			t.Errorf("%s: %d aliases for %d projects", kind, aliases, n)
		}
	}
	// The measured case that broke: a sweep with the changed list for 5 projects was 280.
	if pollBatchSize(pollBusy) >= 4 || pollBatchSize(pollSweep) >= 6 {
		t.Fatal("busy (74/project) and sweep (43/project) need smaller batches")
	}
}

// fakeComplexity answers poll queries like GitLab: it refuses a query whose aliased projects cost
// more than limit points.
func fakeComplexity(t *testing.T, limit int, requests *atomic.Int32) {
	alias := regexp.MustCompile(`p\d+: project\(fullPath:`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		kind := pollChanged
		if strings.Contains(body.Query, "iids:") {
			kind = pollBusy
		} else if strings.Contains(body.Query, "state: opened") {
			kind = pollSweep
		}
		n := len(alias.FindAllString(body.Query, -1))
		if cost := n * pollCost[kind]; cost > limit {
			fmt.Fprintf(w, `{"errors":[{"message":"Query has complexity of %d, which exceeds max complexity of %d"}]}`, cost, limit)
			return
		}
		data := map[string]any{}
		for i := range n {
			data[fmt.Sprintf("p%d", i)] = map[string]any{"open": map[string]any{"count": 0, "nodes": []any{}}, "changed": map[string]any{"count": 0, "nodes": []any{}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MRDASH_GRAPHQL_URL", srv.URL)
	t.Setenv("MRDASH_RATE_PER_MIN", "0")
}

func TestPollFitsRealisticProjectCountsUnderTheLimit(t *testing.T) {
	var requests atomic.Int32
	fakeComplexity(t, maxComplexity, &requests)
	projects := make([]string, 12)
	iids := map[string][]string{}
	for i := range projects {
		projects[i] = fmt.Sprintf("g/p%d", i)
		iids[projects[i]] = []string{"1", "2"}
	}
	for _, kind := range []pollKind{pollChanged, pollBusy, pollSweep} {
		got, err := fetchPoll(context.Background(), projects, kind, time.Now(), iids)
		if err != nil || len(got) != len(projects) {
			t.Fatalf("%s: %d projects, %v", kind, len(got), err)
		}
	}
}

func TestPollHalvesTheBatchWhenGitLabSaysTooComplex(t *testing.T) {
	var requests atomic.Int32
	fakeComplexity(t, 100, &requests) // a stricter GitLab than measured: 2 sweep projects per query
	projects := []string{"a", "b", "c", "d", "e"}
	got, err := fetchPoll(context.Background(), projects, pollSweep, time.Now(), nil)
	if err != nil || len(got) != 5 {
		t.Fatalf("got %d projects, %v", len(got), err)
	}
	if n := requests.Load(); n < 3 || n > 6 {
		t.Fatalf("%d requests: want a refusal, then batches of 2 (3 requests) plus the halving steps", n)
	}
	// Even one project too complex: a clear error, not a loop.
	fakeComplexity(t, 10, &requests)
	if _, err := fetchPoll(context.Background(), projects, pollSweep, time.Now(), nil); !isComplexityErr(err) {
		t.Fatalf("want the complexity error, got %v", err)
	}
}
