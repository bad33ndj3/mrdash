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

func TestCheckQueryAliasesAllProjectsInOneRequest(t *testing.T) {
	q := checkQuery(3)
	for _, want := range []string{"$p2: ID!", "p0: project(fullPath: $p0)", "p2: project(fullPath: $p2)", "state: opened", "detailedMergeStatus"} {
		if !strings.Contains(q, want) {
			t.Errorf("check query misses %q", want)
		}
	}
}

func checkRes(open []gqlMR, openCount int) *checkProject {
	r := &checkProject{}
	r.Open.Nodes, r.Open.Count = open, openCount
	return r
}

func iidsOf(ids []mrID) string {
	var out []string
	for _, id := range ids {
		out = append(out, id.iid)
	}
	return strings.Join(out, ",")
}

func TestDiffCheckReadsOnlyWhatChanged(t *testing.T) {
	const p = "g/api"
	same := pollNode("1", "t1", "SUCCESS")
	moved := pollNode("2", "t1", "RUNNING") // pipeline moved on: updatedAt did not change
	snap := &Snapshot{MRs: map[string]*MR{
		"api!1": {Ref: "api!1", Project: p, IID: "1", UpdatedAt: "t1", FP: fpOf(same)},
		"api!2": {Ref: "api!2", Project: p, IID: "2", UpdatedAt: "t1", FP: fpOf(pollNode("2", "t1", "PENDING"))},
		"api!3": {Ref: "api!3", Project: p, IID: "3", UpdatedAt: "t1", FP: "x"},                                   // left the open list
		"api!4": {Ref: "api!4", Project: p, IID: "4", UpdatedAt: "t1", MergedAt: "2026-11-01T00:00:00Z", FP: "y"}, // merged, stays
	}}

	bot := pollNode("9", "t9", "")
	bot.Author.Username = "service_account_bot"
	sw := checkRes([]gqlMR{same, moved, pollNode("5", "t2", ""), bot}, 4)
	if got, _ := diffCheck(snap, map[string]*checkProject{p: sw}); iidsOf(got) != "2,3,5" {
		t.Fatalf("re-read %q, want 2 (pipeline), 3 (gone from open), 5 (new); not 1 (same), 4 (merged), 9 (bot)", iidsOf(got))
	}
	sw.Open.Count = 101
	if _, tooMany := diffCheck(snap, map[string]*checkProject{p: sw}); !tooMany {
		t.Fatal("more open MRs than one page must ask for a full load")
	}
}

// GitLab's limit is 250 complexity points per query. With the measured cost per project, no batch
// may come near it.
func TestCheckBatchesStayUnderGitLabComplexity(t *testing.T) {
	n := checkBatchSize()
	if got := n * checkCost; got > maxComplexity*9/10 || n < 1 || n >= 6 {
		t.Errorf("%d projects cost %d", n, got)
	}
	if aliases := strings.Count(checkQuery(n), ": project(fullPath:"); aliases != n {
		t.Errorf("%d aliases for %d projects", aliases, n)
	}
}

// fakeComplexity answers check queries like GitLab: it refuses a query whose aliased projects cost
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
		n := len(alias.FindAllString(body.Query, -1))
		if cost := n * checkCost; cost > limit {
			fmt.Fprintf(w, `{"errors":[{"message":"Query has complexity of %d, which exceeds max complexity of %d"}]}`, cost, limit)
			return
		}
		data := map[string]any{}
		for i := range n {
			data[fmt.Sprintf("p%d", i)] = map[string]any{"open": map[string]any{"count": 0, "nodes": []any{}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MRDASH_GRAPHQL_URL", srv.URL)
	t.Setenv("MRDASH_RATE_PER_MIN", "0")
}

func TestCheckFitsRealisticProjectCountsUnderTheLimit(t *testing.T) {
	var requests atomic.Int32
	fakeComplexity(t, maxComplexity, &requests)
	projects := make([]string, 12)
	for i := range projects {
		projects[i] = fmt.Sprintf("g/p%d", i)
	}
	got, err := fetchCheck(context.Background(), projects)
	if err != nil || len(got) != len(projects) {
		t.Fatalf("%d projects, %v", len(got), err)
	}
}

func TestCheckHalvesTheBatchWhenGitLabSaysTooComplex(t *testing.T) {
	var requests atomic.Int32
	fakeComplexity(t, 100, &requests) // a stricter GitLab than measured: 2 projects per query
	projects := []string{"a", "b", "c", "d", "e"}
	got, err := fetchCheck(context.Background(), projects)
	if err != nil || len(got) != 5 {
		t.Fatalf("got %d projects, %v", len(got), err)
	}
	if n := requests.Load(); n < 3 || n > 6 {
		t.Fatalf("%d requests: want a refusal, then batches of 2 (3 requests) plus the halving steps", n)
	}
	// Even one project too complex: a clear error, not a loop.
	fakeComplexity(t, 10, &requests)
	if _, err := fetchCheck(context.Background(), projects); !isComplexityErr(err) {
		t.Fatalf("want the complexity error, got %v", err)
	}
}

// Only a check without failed reads counts as "checked": a failed read may hide a change.
func TestApplyCheckMovesCheckedOnlyWhenEveryReadWorked(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := &Store{cfg: testCfg, snap: testSnap("oud")}
	before := s.snap.GeneratedAt
	started := time.Now()
	if failed, _ := s.applyCheck([]refetched{{id: mrID{"a/b", "2"}, failed: true}}, started); failed != 1 {
		t.Fatalf("failed = %d", failed)
	}
	if s.snap.GeneratedAt != before {
		t.Fatalf("checked time moved after a failed read: %s", s.snap.GeneratedAt)
	}
	gone := refetched{id: mrID{"a/b", "1"}, at: started} // merged long ago or closed: m nil
	if failed, _ := s.applyCheck([]refetched{gone}, started); failed != 0 || s.snap.MRs["b!1"] != nil {
		t.Fatal("a closed MR must leave the snapshot")
	}
	if s.snap.GeneratedAt != started.Format(time.RFC3339) {
		t.Errorf("checked = %s, want the check start", s.snap.GeneratedAt)
	}
	// A full load that started before this check must not bring the closed MR back.
	next := testSnap("full load van voor de check")
	s.keepNewerLocked(next, started.Add(-time.Minute))
	if next.MRs["b!1"] != nil || next.GeneratedAt != started.Format(time.RFC3339) {
		t.Errorf("full load undid the check: %v, checked %s", next.MRs["b!1"], next.GeneratedAt)
	}
}
