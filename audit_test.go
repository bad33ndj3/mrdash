package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAuditAppendAndReadNewestFirst(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	if got, err := readAudit(10); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no file must give an empty list, got %v %v", got, err)
	}
	m := &MR{Ref: "api!1", Project: "x/api", Author: "auteur", Reviewers: []Reviewer{{Username: "a"}}}
	p := setReviewersPlan(m, []string{"a", "me"}, "eerste")
	p.Action = "claim"
	if err := writeAudit("me", p); err != nil {
		t.Fatal(err)
	}
	if err := writeAudit("me", PlanTopic(m, " nieuw ")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mrdash", "audit.jsonl")
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", st, err)
	}
	if st, _ := os.Stat(filepath.Dir(path)); st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode())
	}
	got, err := readAudit(10)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
	if got[0].Action != "topic" || got[0].Before != "" || got[0].After != "nieuw" || got[0].User != "me" {
		t.Fatalf("newest first: %+v", got[0])
	}
	if got[1].Action != "claim" || got[1].Ref != "api!1" || got[1].Time == "" {
		t.Fatalf("second: %+v", got[1])
	}
	after, _ := got[1].After.([]any)
	if len(after) != 2 || after[1] != "me" {
		t.Fatalf("after %v", got[1].After)
	}
	if one, _ := readAudit(1); len(one) != 1 || one[0].Action != "topic" {
		t.Fatalf("limit: %v", one)
	}
}

func TestAuditDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	p := PlanTopic(&MR{Ref: "api!1"}, "x")
	p.DryRun = true
	if err := writeAudit("me", p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mrdash")); !os.IsNotExist(err) {
		t.Fatalf("dry run must not create anything: %v", err)
	}
}

func TestAuditFallsBackToHome(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/h")
	if p, _ := auditPath(); p != "/h/.local/state/mrdash/audit.jsonl" {
		t.Fatal(p)
	}
}

func TestPlansCarryAuditData(t *testing.T) {
	m := &MR{Ref: "api!1", Author: "auteur", Reviewers: []Reviewer{{Username: "a"}, {Username: "b"}}}
	p, err := PlanHandover(m, "a", "c")
	if err != nil || p.Action != "handover" || !slices.Equal(p.Before.([]string), []string{"a", "b"}) || !slices.Equal(p.After.([]string), []string{"b", "c"}) {
		t.Fatalf("%+v %v", p, err)
	}
}
