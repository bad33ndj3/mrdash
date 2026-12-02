package main

import (
	"slices"
	"testing"
)

func TestClaimableSkipsOwnMRs(t *testing.T) {
	need := []Group{{Name: "svc/", Type: "CODE_OWNER", NeedsPickup: true}}
	s := &Snapshot{Me: "me", MRs: map[string]*MR{
		"a!1": {Ref: "a!1", Author: "me", Groups: need},
		"a!2": {Ref: "a!2", Author: "ander", Groups: need},
	}}
	got := buildViews(s).Claimable
	if len(got) != 1 || got[0] != "a!2" {
		t.Fatalf("got %v", got)
	}
}

func TestMineSortsByActionReadyFirstDraftLast(t *testing.T) {
	mk := func(ref, key, at string) *MR {
		return &MR{Ref: ref, Author: "me", UpdatedAt: at, Status: Status{Key: key, Rank: rank(key), Sort: sortOf(key)}}
	}
	s := &Snapshot{Me: "me", MRs: map[string]*MR{
		"a!1": mk("a!1", "draft", "2026-12-01T12:00:00Z"),
		"a!2": mk("a!2", "approval", "2026-12-01T09:00:00Z"),
		"a!3": mk("a!3", "ready", "2026-12-01T08:00:00Z"),
		"a!4": mk("a!4", "pipeline_failed", "2026-12-01T10:00:00Z"),
		"a!5": mk("a!5", "approval", "2026-12-01T11:00:00Z"), // same action as a!2, newer: first
		"a!6": mk("a!6", "train", "2026-12-01T13:00:00Z"),
	}}
	got := buildViews(s).Mine
	want := []string{"a!3", "a!4", "a!5", "a!2", "a!6", "a!1"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for _, k := range statusOrder {
		if sortOf(k) < 0 {
			t.Fatalf("status %q missing from actionOrder", k)
		}
	}
}
