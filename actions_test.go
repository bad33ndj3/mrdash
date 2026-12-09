package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestParseReviewerNote(t *testing.T) {
	add, rm := parseReviewerNote("requested review from @a.b, @c-d, and @e and removed review request for @f")
	if !slices.Equal(add, []string{"a.b", "c-d", "e"}) || !slices.Equal(rm, []string{"f"}) {
		t.Fatalf("got added %v removed %v", add, rm)
	}
}

func TestPlanGroupReviewer(t *testing.T) {
	m := &MR{Ref: "api!1", Author: "auteur", Reviewers: []Reviewer{{Username: "a"}, {Username: "b"}, {Username: "c"}}, Groups: []Group{
		{Name: "QA", Type: "REGULAR", Eligible: []string{"a", "b", "c"}, Assigned: []string{"a", "b", "c"}},
		{Name: "contracting", Type: "CODE_OWNER", Eligible: []string{"a", "b", "me"}, Assigned: []string{"a", "b"}},
		{Name: "rbac", Type: "CODE_OWNER", Eligible: []string{"b", "c"}, Assigned: []string{"b", "c"}},
	}}
	p, err := PlanGroupReviewer(m, "contracting", "me")
	if err != nil {
		t.Fatal(err)
	}
	// a goes (only contracting), b stays (also in rbac), c is another group's reviewer.
	if got := p.Variables["users"].([]string); !slices.Equal(got, []string{"b", "c", "me"}) {
		t.Fatalf("reviewers %v", got)
	}
	if _, err := PlanGroupReviewer(m, "QA", "a"); err == nil {
		t.Fatal("QA is not a codeowner-groep and must be refused")
	}
}

func canMR(c Can) *MR {
	return &MR{Ref: "api!7", Project: "acme/api", IID: "7", Author: "me", HeadSha: "abc123", PipelineID: "gid://gitlab/Ci::Pipeline/7",
		Status: Status{Label: "Ready to merge"}, Can: c, AutoMergeStrategies: []string{"merge_when_checks_pass"}}
}

func TestMergePlans(t *testing.T) {
	p, err := PlanMerge(canMR(Can{Merge: true}))
	if err != nil || p.Action != "merge" || p.Variables["sha"] != "abc123" || p.Variables["iid"] != "7" || p.Notice == "" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, ok := p.Variables["strategy"]; ok {
		t.Fatal("a plain merge has no strategy")
	}
	if p.Before != "Ready to merge" || p.After != "merged" {
		t.Fatalf("audit %v -> %v", p.Before, p.After)
	}
	if p, err := PlanMergeTrain(canMR(Can{MergeTrain: true})); err != nil || p.Variables["strategy"] != "MERGE_TRAIN" || p.Action != "merge_train" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := PlanMerge(canMR(Can{MergeTrain: true})); err == nil {
		t.Fatal("merge must be refused when Can.Merge is false")
	}
	if _, err := PlanMergeTrain(canMR(Can{Merge: true})); err == nil {
		t.Fatal("merge_train must be refused when Can.MergeTrain is false")
	}
}

func TestAutoMergePlans(t *testing.T) {
	m := canMR(Can{AutoMergeOn: true})
	p, err := PlanAutoMerge(m, true)
	if err != nil || p.Variables["strategy"] != "MERGE_WHEN_CHECKS_PASS" || p.Action != "automerge_on" {
		t.Fatalf("%+v %v", p, err)
	}
	m.AutoMergeStrategies = []string{"add_to_merge_train_when_checks_pass"}
	if p, _ := PlanAutoMerge(m, true); p.Variables["strategy"] != "ADD_TO_MERGE_TRAIN_WHEN_CHECKS_PASS" {
		t.Fatalf("train strategy goes first: %+v", p.Variables)
	}
	if _, err := PlanAutoMerge(m, false); err == nil {
		t.Fatal("off must be refused when Can.AutoMergeOff is false")
	}
	p, err = PlanAutoMerge(canMR(Can{AutoMergeOff: true}), false)
	if err != nil || p.Method != "POST" || p.Path != "projects/acme%2Fapi/merge_requests/7/cancel_auto_merge" || p.Action != "automerge_off" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := PlanAutoMerge(canMR(Can{}), true); err == nil {
		t.Fatal("on must be refused when Can.AutoMergeOn is false")
	}
}

func TestRetryRebaseReadyPlans(t *testing.T) {
	p, err := PlanRetry(canMR(Can{Retry: true}))
	if err != nil || p.Variables["id"] != "gid://gitlab/Ci::Pipeline/7" {
		t.Fatalf("%+v %v", p, err)
	}
	p, err = PlanRebase(canMR(Can{Rebase: true}))
	if err != nil || p.Method != "PUT" || !strings.HasSuffix(p.Path, "/merge_requests/7/rebase") {
		t.Fatalf("%+v %v", p, err)
	}
	p, err = PlanReady(canMR(Can{Ready: true}), "me")
	if err != nil || p.Variables["draft"] != false || p.Before != "draft" || p.After != "ready" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := PlanReady(canMR(Can{Ready: true}), "ander"); err == nil || !strings.Contains(err.Error(), "only the author") {
		t.Fatalf("only the author may set ready: %v", err)
	}
	for name, f := range map[string]func(*MR) (*Plan, error){"retry": PlanRetry, "rebase": PlanRebase} {
		if _, err := f(canMR(Can{})); err == nil {
			t.Fatalf("%s must be refused when its Can flag is false", name)
		}
	}
	if _, err := PlanReady(canMR(Can{}), "me"); err == nil {
		t.Fatal("ready must be refused when Can.Ready is false")
	}
	p, err = PlanDraft(canMR(Can{Draft: true}), "me")
	if err != nil || p.Variables["draft"] != true || p.Mutation != setDraftMutation || p.Before != "ready" || p.After != "draft" || p.Notice == "" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := PlanDraft(canMR(Can{Draft: true}), "ander"); err == nil || !strings.Contains(err.Error(), "only the author") {
		t.Fatalf("only the author may set draft: %v", err)
	}
	if _, err := PlanDraft(canMR(Can{}), "me"); err == nil {
		t.Fatal("draft must be refused when Can.Draft is false")
	}
}

func TestNoticesOnReviewerAndTopicPlans(t *testing.T) {
	m := &MR{Ref: "a!1", Author: "x", Reviewers: []Reviewer{{Username: "a"}}}
	p, _ := PlanHandover(m, "a", "b")
	if !strings.Contains(p.Notice, "both new and removed") {
		t.Fatalf("reviewer notice %q", p.Notice)
	}
	if p := PlanTopic(m, " t "); !p.Local || p.Mutation != "" || p.Path != "" || !strings.Contains(p.Notice, "nothing goes to GitLab") || p.After != "t" {
		t.Fatalf("topic plan must be local: %+v", p)
	}
}

func TestPlanForUnknownAction(t *testing.T) {
	if _, err := planFor("delete", canMR(Can{}), "me", ActionRequest{}); err == nil {
		t.Fatal("unknown action must fail")
	}
}

// RunRest sends the REST plan to the same origin as MRDASH_GRAPHQL_URL and turns non-2xx into an error.
func TestRunRest(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		if strings.HasSuffix(r.URL.Path, "cancel_auto_merge") {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"message":"niet aan"}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"rebase_in_progress":true}`)
	}))
	defer srv.Close()
	t.Setenv("MRDASH_GRAPHQL_URL", srv.URL+"/graphql")

	p, _ := PlanRebase(canMR(Can{Rebase: true}))
	if err := p.Run(); err != nil {
		t.Fatal(err)
	}
	p.DryRun = true
	if err := p.Run(); err != nil || len(got) != 1 {
		t.Fatalf("a dry-run must send nothing: %v %v", err, got)
	}
	if got[0] != "PUT /api/v4/projects/acme%2Fapi/merge_requests/7/rebase" {
		t.Fatalf("request %q", got[0])
	}
	off, _ := PlanAutoMerge(canMR(Can{AutoMergeOff: true}), false)
	if err := off.Run(); err == nil || !strings.Contains(err.Error(), "niet aan") {
		t.Fatalf("409 must be an error with the body: %v", err)
	}
}

// The --yes refusal must fire before any network call: no GraphQL URL, no glab on PATH.
func TestMergeNeedsYesBeforeAnyNetworkCall(t *testing.T) {
	t.Setenv("MRDASH_GRAPHQL_URL", "http://127.0.0.1:1/graphql") // would fail with "connection refused"
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{{"merge", "api!1"}, {"merge", "api!1", "--train"}, {"merge", "--train", "api!1"}} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "--yes") || !strings.Contains(err.Error(), "--dry-run") || !strings.Contains(err.Error(), "AI agents never merge") {
			t.Fatalf("%v: got %v", args, err)
		}
	}
	for _, c := range []struct {
		action   string
		dry, yes bool
		refused  bool
	}{
		{"merge", false, false, true}, {"merge_train", false, false, true},
		{"merge", true, false, false}, {"merge", false, true, false}, {"merge_train", true, false, false},
		{"retry", false, false, false}, {"automerge_on", false, false, false},
	} {
		if err := requireYes(c.action, c.dry, c.yes); (err != nil) != c.refused {
			t.Fatalf("%+v: got %v", c, err)
		}
	}
}

func TestBulkCheck(t *testing.T) {
	for _, a := range []string{"merge", "merge_train", "rebase", "ready", "set", "handover", "", "nope"} {
		err := bulkCheck(BulkRequest{Action: a, Refs: []string{"a!1"}})
		if err == nil || err.Error() != "this action cannot run in bulk" {
			t.Errorf("%q: %v", a, err)
		}
	}
	if bulkCheck(BulkRequest{Action: "retry"}) == nil {
		t.Fatal("empty refs must be refused")
	}
	if bulkCheck(BulkRequest{Action: "retry", Refs: make([]string, 51)}) == nil {
		t.Fatal("51 refs must be refused")
	}
	for a := range bulkActions {
		if err := bulkCheck(BulkRequest{Action: a, Refs: make([]string, 50)}); err != nil {
			t.Errorf("%s with 50 refs: %v", a, err)
		}
	}
}

func TestBulkPlanMixOfPlannableAndSkipped(t *testing.T) {
	req := BulkRequest{Action: "retry"}
	ok, no := canMR(Can{Retry: true}), canMR(Can{})
	no.Ref = "api!8"
	p, err := bulkPlan("retry", ok, "me", req)
	if err != nil || p.Action != "retry" || p.Ref != "api!7" || !strings.HasPrefix(p.Guard, "w:") {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := bulkPlan("retry", no, "me", req); err == nil {
		t.Fatal("an MR that cannot retry must be skipped")
	}
	// topic: the same text goes to every MR.
	tp, err := bulkPlan("topic", ok, "me", BulkRequest{Action: "topic", Topic: " dark mode "})
	if err != nil || tp.After != "dark mode" {
		t.Fatalf("%+v %v", tp, err)
	}
	// claim: your own MR cannot be claimed.
	if _, err := bulkPlan("claim", ok, "me", BulkRequest{Action: "claim"}); err == nil {
		t.Fatal("own MR must be skipped")
	}
	// merge and the rest are refused per MR as well, even with Can.Merge.
	merge := canMR(Can{Merge: true, MergeTrain: true, Rebase: true})
	for _, a := range []string{"merge", "merge_train", "rebase", "ready", "set", "handover"} {
		if _, err := bulkPlan(a, merge, "me", BulkRequest{Action: a}); err == nil {
			t.Errorf("%s must be refused in bulk", a)
		}
	}
}

func TestDoBulkBadRequestNeedsNoNetwork(t *testing.T) {
	s := &Store{}
	res, err := s.DoBulk(BulkRequest{Action: "merge", Refs: []string{"a!1"}})
	if err == nil || len(res.Plans)+len(res.Skipped)+len(res.Failed) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := s.DoBulk(BulkRequest{Action: "retry"}); err == nil {
		t.Fatal("empty refs")
	}
}

func TestCLIRefusesBulkMerge(t *testing.T) {
	for _, args := range [][]string{
		{"merge", "--mr", "api!1", "--mr", "api!2", "--dry-run"},
		{"merge", "--train", "--mr", "api!1", "--yes"},
	} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "no bulk merge") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := run([]string{"rebase", "--mr", "api!1"}); err == nil || !strings.Contains(err.Error(), "cannot run in bulk") {
		t.Errorf("rebase: %v", err)
	}
}

func TestEveryGitLabPlanHasAGuard(t *testing.T) {
	a := &Plan{Mutation: setReviewersMutation, Variables: map[string]any{"p": "x", "iid": "1", "users": []string{"anna", "bob"}}}
	b := &Plan{Mutation: setReviewersMutation, Variables: map[string]any{"p": "x", "iid": "1", "users": []string{"bob", "anna"}}}
	c := &Plan{Mutation: setReviewersMutation, Variables: map[string]any{"p": "x", "iid": "1", "users": []string{"anna"}}}
	if planDigest(a) != planDigest(b) {
		t.Error("reviewer order must not change the guard")
	}
	if planDigest(a) == planDigest(c) {
		t.Error("another reviewer list must change the guard")
	}
	m := &MR{Ref: "api!1", Project: "p", IID: "1", Author: "me", Can: Can{Draft: true}}
	p, err := planFor("draft", m, "me", ActionRequest{})
	if err != nil || !strings.HasPrefix(p.Guard, "w:") {
		t.Fatalf("draft plan guard = %q, %v", p.Guard, err)
	}
}

// A new commit or another auto-merge strategy is another guard.
func TestGuardCoversShaAndStrategy(t *testing.T) {
	m := canMR(Can{AutoMergeOn: true})
	a, _ := planFor("automerge_on", m, "me", ActionRequest{})
	m.AutoMergeStrategies = []string{"add_to_merge_train_when_checks_pass"}
	b, _ := planFor("automerge_on", m, "me", ActionRequest{})
	m.HeadSha = "def456"
	c, _ := planFor("automerge_on", m, "me", ActionRequest{})
	if a.Guard == b.Guard || b.Guard == c.Guard {
		t.Fatalf("guards must differ: %s %s %s", a.Guard, b.Guard, c.Guard)
	}
}

func TestPlanRemoveReviewer(t *testing.T) {
	m := &MR{Ref: "a!1", Author: "x", Reviewers: []Reviewer{{Username: "a"}, {Username: "b"}}}
	p, err := PlanRemoveReviewer(m, "a")
	if err != nil || p.Action != "remove" || !slices.Equal(p.After.([]string), []string{"b"}) {
		t.Fatalf("got %+v, %v", p, err)
	}
	if _, err := PlanRemoveReviewer(m, "zz"); err == nil {
		t.Fatal("a non-reviewer must be refused")
	}
}

func TestPlanGroupReviewersOneWrite(t *testing.T) {
	m := &MR{Ref: "a!1", Author: "x", Reviewers: []Reviewer{{Username: "a"}, {Username: "b"}},
		Groups: []Group{
			{Name: "G1", Type: "CODE_OWNER", Eligible: []string{"a", "c"}, Assigned: []string{"a"}},
			{Name: "G2", Type: "CODE_OWNER", Eligible: []string{"b", "d"}, Assigned: []string{"b"}},
		}}
	p, err := PlanGroupReviewers(m, map[string]string{"G1": "c", "G2": "d"})
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(slices.Values(p.After.([]string))); !slices.Equal(got, []string{"c", "d"}) {
		t.Fatalf("got %v", got)
	}
}
