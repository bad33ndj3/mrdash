package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func approvalMR(draft bool) (gqlMR, MR) {
	g := gqlMR{}
	m := MR{Author: "auteur", Draft: draft, Groups: []Group{{Name: "svc/", Type: "CODE_OWNER", Required: 1}}, Reviewers: []Reviewer{}}
	return g, m
}

func TestDraftKeepsRedPipelineAndConflictAsLabels(t *testing.T) {
	g, m := approvalMR(true)
	m.Pipeline, m.Conflicts, m.OpenThreads = "FAILED", true, 3
	st := statusOf(g, m)
	if st.Key != "draft" || !slices.Equal(st.Labels, []string{"Pipeline failed", "Conflict"}) {
		t.Fatalf("got %+v", st)
	}
	if rank("draft") != rank("merged")+1 {
		t.Fatalf("draft must come right after merged: %v", statusOrder)
	}
	// A gemerged MR stays gemerged, even when it was a draft.
	m.MergedAt = "2026-12-01T10:00:00Z"
	if st := statusOf(g, m); st.Key != "merged" || len(st.Labels) != 0 {
		t.Fatalf("got %+v", st)
	}
}

func TestAutoMergeIsLabelUnderRealBlocker(t *testing.T) {
	g, m := approvalMR(false)
	g.AutoMergeEnabled = true
	st := statusOf(g, m)
	if st.Key != "approval" || len(st.Labels) != 1 || st.Labels[0] != "Auto-merge on" {
		t.Fatalf("got %+v", st)
	}
	strategy := "merge_when_checks_pass"
	g.AutoMergeStrategy = &strategy
	m.Pipeline = "FAILED"
	st = statusOf(g, m)
	if st.Key != "pipeline_failed" || st.Labels[0] != "Auto-merge on: merges when checks pass" {
		t.Fatalf("got %+v", st)
	}
	// No auto-merge, no label.
	g.AutoMergeEnabled = false
	if st := statusOf(g, m); len(st.Labels) != 0 {
		t.Fatalf("got %+v", st)
	}
}

func TestApprovalComesBeforeOpenThreads(t *testing.T) {
	g, m := approvalMR(false)
	m.OpenThreads, m.Pipeline = 2, "SUCCESS"
	if st := statusOf(g, m); st.Key != "approval" {
		t.Fatalf("not approved + threads: got %+v", st)
	}
	g.Approved = true
	if st := statusOf(g, m); st.Key != "threads" {
		t.Fatalf("approved + threads: got %+v", st)
	}
	if rank("approval") > rank("threads") {
		t.Fatalf("order %v", statusOrder)
	}
}

func TestAbsAvatar(t *testing.T) {
	if got := absAvatar("/uploads/a.png"); got != "https://gitlab.com/uploads/a.png" {
		t.Fatal(got)
	}
	if got := absAvatar("https://secure.gravatar.com/x"); got != "https://secure.gravatar.com/x" {
		t.Fatal(got)
	}
}

func TestPreview(t *testing.T) {
	if got := preview("\n  eerste regel  \nrest"); got != "eerste regel" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("é", 200)
	if got := preview(long); len([]rune(got)) != previewMax || !strings.HasSuffix(got, "…") {
		t.Fatalf("got %d runes", len([]rune(got)))
	}
	if preview("   \n ") != "" {
		t.Fatal("blank body must give empty preview")
	}
}

func TestExtractThreads(t *testing.T) {
	var d gqlDiscussions
	js := `{"pageInfo":{"hasNextPage":true},"nodes":[
	 {"id":"1","resolvable":true,"resolved":false,"notes":{"nodes":[{"url":"u1","body":"Waarom?\nmeer","author":{"username":"anna","name":"Anna","avatarUrl":"/a.png"}}]}},
	 {"id":"2","resolvable":true,"resolved":true,"notes":{"nodes":[{"url":"u2","body":"klaar","author":{"username":"bob"}}]}},
	 {"id":"3","resolvable":false,"resolved":false,"notes":{"nodes":[{"url":"u3","body":"fyi","author":{"username":"bob"}}]}},
	 {"id":"4","resolvable":true,"resolved":false,"notes":{"nodes":[]}}]}`
	if err := json.Unmarshal([]byte(js), &d); err != nil {
		t.Fatal(err)
	}
	users := map[string]User{}
	th, truncated := extractThreads(d, users)
	if !truncated || len(th) != 1 || th[0] != (Thread{ID: "1", Author: "anna", Preview: "Waarom?", URL: "u1"}) {
		t.Fatalf("got %+v truncated=%v", th, truncated)
	}
	if users["anna"].Avatar != "https://gitlab.com/a.png" {
		t.Fatalf("users %+v", users)
	}
	if _, ok := users["bob"]; ok {
		t.Fatal("only authors of kept threads are remembered")
	}
}

func TestBuildMRFillsSort(t *testing.T) {
	users := map[string]User{}
	ready := buildMR("x/api", false, gqlMR{IID: "1", State: "opened", Approved: true, HeadPipeline: &struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}{"gid://gitlab/Ci::Pipeline/1", "SUCCESS"}}, users)
	draft := buildMR("x/api", false, gqlMR{IID: "2", State: "opened", Draft: true}, users)
	if ready.Status.Key != "ready" || ready.Status.Sort != 0 || draft.Status.Key != "draft" || draft.Status.Sort <= ready.Status.Sort {
		t.Fatalf("ready %+v draft %+v", ready.Status, draft.Status)
	}
	if ready.PipelineID != "gid://gitlab/Ci::Pipeline/1" {
		t.Fatalf("pipeline id %q", ready.PipelineID)
	}
}

func TestPreviewStripsMarkdownAndEmoji(t *testing.T) {
	for in, want := range map[string]string{
		"**🔴 P1 · Ontbrekende test**":          "P1 · Ontbrekende test",
		"## Titel":                             "Titel",
		"> quote van iemand":                   "quote van iemand",
		"- **Let op** het `foo` pad":           "Let op het foo pad",
		"__zwaar__":                            "zwaar",
		"⚠️ Waarom hier geen transactie? 🤔":    "Waarom hier geen transactie?",
		"🔴\n\n  echte tekst":                   "echte tekst",
		"Gewone zin met a-b en 3 > 2 en # nr":  "Gewone zin met a-b en 3 > 2 en # nr",
		"geen emoji, wel — streepje en → pijl": "geen emoji, wel — streepje en → pijl",
	} {
		if got := preview(in); got != want {
			t.Errorf("preview(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCanOf(t *testing.T) {
	allowed := func(g *gqlMR) {
		g.UserPermissions.CanMerge, g.UserPermissions.PushToSourceBranch, g.UserPermissions.UpdateMergeRequest = true, true, true
	}
	train := "merge_train"
	car := &struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}{"c1", "IDLE"}
	pipe := func(status string) *struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} {
		return &struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}{"gid://gitlab/Ci::Pipeline/9", status}
	}
	autoStrategy := "merge_when_checks_pass"
	for _, tc := range []struct {
		name  string
		g     gqlMR
		train bool
		want  Can
	}{
		{"ready, no train", gqlMR{State: "opened", Approved: true, HeadPipeline: pipe("SUCCESS"), AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}},
			false, Can{Merge: true, Draft: true}},
		{"ready, train offers merge_train", gqlMR{State: "opened", Approved: true, HeadPipeline: pipe("SUCCESS"), AvailableAutoMergeStrategies: []string{train, "add_to_merge_train_when_checks_pass"}},
			true, Can{MergeTrain: true, Draft: true}},
		{"ready in train project without merge_train offered: no plain merge", gqlMR{State: "opened", Approved: true, HeadPipeline: pipe("SUCCESS"), AvailableAutoMergeStrategies: []string{"add_to_merge_train_when_checks_pass"}},
			true, Can{Draft: true}},
		{"ready but auto-merge already on", gqlMR{State: "opened", Approved: true, HeadPipeline: pipe("SUCCESS"), AutoMergeEnabled: true, AutoMergeStrategy: &autoStrategy, AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}},
			false, Can{AutoMergeOff: true, Draft: true}},
		{"waiting for approval: auto-merge on is offered", gqlMR{State: "opened", HeadPipeline: pipe("RUNNING"), AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}},
			false, Can{AutoMergeOn: true, Draft: true}},
		{"auto-merge on, not in train", gqlMR{State: "opened", HeadPipeline: pipe("RUNNING"), AutoMergeEnabled: true, AutoMergeStrategy: &autoStrategy, AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}},
			false, Can{AutoMergeOff: true, Draft: true}},
		{"in the train: nothing, not even draft", gqlMR{State: "opened", Approved: true, HeadPipeline: pipe("SUCCESS"), AutoMergeEnabled: true, MergeTrainCar: car, AvailableAutoMergeStrategies: []string{train}},
			true, Can{}},
		{"red pipeline: retry (and auto-merge on)", gqlMR{State: "opened", HeadPipeline: pipe("FAILED"), AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}},
			false, Can{Retry: true, AutoMergeOn: true, Draft: true}},
		{"red pipeline without id: no retry", gqlMR{State: "opened", HeadPipeline: &struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}{"", "FAILED"}}, false, Can{Draft: true}},
		{"draft: ready, no auto-merge", gqlMR{State: "opened", Draft: true, AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}},
			false, Can{Ready: true}},
		{"diverged: rebase", gqlMR{State: "opened", DivergedFromTargetBranch: true}, false, Can{Rebase: true, Draft: true}},
		{"diverged with conflicts: no rebase", gqlMR{State: "opened", DivergedFromTargetBranch: true, Conflicts: true}, false, Can{Draft: true}},
		{"rebase already running", gqlMR{State: "opened", DivergedFromTargetBranch: true, RebaseInProgress: true}, false, Can{Draft: true}},
		{"merged: all false", gqlMR{State: "merged", Approved: true, MergedAt: new(string), HeadPipeline: pipe("FAILED"), DivergedFromTargetBranch: true}, false, Can{}},
		{"closed: all false", gqlMR{State: "closed", Draft: true, DivergedFromTargetBranch: true}, false, Can{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed(&tc.g)
			m := buildMR("x/p", tc.train, tc.g, map[string]User{})
			if m.Can != tc.want {
				t.Fatalf("status %s: got %+v want %+v", m.Status.Key, m.Can, tc.want)
			}
		})
	}
	t.Run("no permissions: nothing", func(t *testing.T) {
		g := gqlMR{State: "opened", Draft: true, DivergedFromTargetBranch: true, HeadPipeline: pipe("FAILED"), AvailableAutoMergeStrategies: []string{"merge_when_checks_pass"}}
		if m := buildMR("x/p", false, g, map[string]User{}); m.Can != (Can{}) {
			t.Fatalf("got %+v", m.Can)
		}
	})
}

// Old topic comments are only read for the one-time import into topics.json.
func TestTopicFromNotes(t *testing.T) {
	note := func(at, body string) gqlNote {
		return gqlNote{ID: "n" + at, CreatedAt: at, Body: body + "\n\n" + topicMarker}
	}
	for _, tc := range []struct {
		name  string
		notes []gqlNote
		want  string
	}{
		{"English comment", []gqlNote{note("1", "Topic: dark mode")}, "dark mode"},
		{"old Dutch comment", []gqlNote{note("1", "Onderwerp: slim laden")}, "slim laden"},
		{"none means no topic", []gqlNote{note("1", "Topic: none")}, ""},
		{"geen means no topic", []gqlNote{note("1", "Onderwerp: geen")}, ""},
		{"newest wins across languages", []gqlNote{note("1", "Onderwerp: oud"), note("2", "Topic: new")}, "new"},
		{"newest none clears an older topic", []gqlNote{note("1", "Topic: a"), note("2", "Topic: none")}, ""},
		{"no marker, no topic", []gqlNote{{ID: "x", CreatedAt: "1", Body: "Topic: sneaky"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := MR{CreatedAt: "2026-01-01T00:00:00Z"}
			applyNotes(&m, tc.notes)
			if m.commentTopic != tc.want || m.Topic != "" {
				t.Fatalf("comment topic %q (Topic %q), want %q and no Topic", m.commentTopic, m.Topic, tc.want)
			}
		})
	}
}
