package main

import (
	"strings"
	"testing"
)

func TestPersonCopyTextGroupsByActionOrder(t *testing.T) {
	mk := func(ref, title string, key, label string) *MR {
		return &MR{Ref: ref, Title: title, URL: "https://gitlab.com/x/-/merge_requests/" + ref, Author: "me", UpdatedAt: "2026-12-0" + ref,
			Reviewers: []Reviewer{{Username: "anna"}}, Status: Status{Key: key, Label: label, Rank: rank(key), Sort: sortOf(key)}}
	}
	s := &Snapshot{Me: "me", MRs: map[string]*MR{
		"1": mk("1", "Eerste", "approval", "Waiting for approval"),
		"2": mk("2", "Tweede", "pipeline_failed", "Pipeline failed"),
		"3": mk("3", "Derde", "approval", "Waiting for approval"),
		"4": mk("4", "Weg", "draft", "Draft"),
	}}
	s.MRs["4"].Reviewers = nil // anna was removed from it
	s.Views = buildViews(s)
	for i := range s.Views.People {
		s.Views.People[i].MRs = append(s.Views.People[i].MRs, PersonMR{Ref: "4", State: "REMOVED"})
	}
	got, err := personCopyText(s, "anna")
	if err != nil {
		t.Fatal(err)
	}
	// Within a status the newest MR comes first.
	// Rode pipeline comes before Wacht op approval (actionOrder); REMOVED and empty statuses are skipped.
	u := "- https://gitlab.com/x/-/merge_requests/"
	want := "Pipeline failed\n" + u + "2 - Tweede\n\nWaiting for approval\n" + u + "3 - Derde\n" + u + "1 - Eerste\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, err := personCopyText(s, "niemand"); err == nil {
		t.Fatal("expected error for unknown person")
	}
}

func TestMrsCopyTextOrderAndUnknown(t *testing.T) {
	mk := func(ref string, key, label, at string) *MR {
		return &MR{Ref: ref, Title: "T" + ref, URL: "https://x/" + ref, UpdatedAt: at, Status: Status{Key: key, Label: label, Rank: rank(key), Sort: sortOf(key)}}
	}
	s := &Snapshot{MRs: map[string]*MR{
		"a!1": mk("a!1", "approval", "Waiting for approval", "2026-12-01"),
		"a!2": mk("a!2", "pipeline_failed", "Pipeline failed", "2026-12-02"),
		"a!3": mk("a!3", "approval", "Waiting for approval", "2026-12-03"),
	}}
	got, err := mrsCopyText(s, []string{"a!1", "a!3", "a!2", "a!1"})
	if err != nil {
		t.Fatal(err)
	}
	want := "Pipeline failed\n- https://x/a!2 - Ta!2\n\nWaiting for approval\n- https://x/a!3 - Ta!3\n- https://x/a!1 - Ta!1\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	_, err = mrsCopyText(s, []string{"a!1", "b!9", "c!4"})
	if err == nil || !strings.Contains(err.Error(), "b!9") || !strings.Contains(err.Error(), "c!4") {
		t.Fatalf("unknown refs must be named: %v", err)
	}
}
