package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func topicSnap(mrs ...*MR) *Snapshot {
	s := &Snapshot{Me: "me", Projects: []string{"g/api"}, MRs: map[string]*MR{}, Warnings: []string{}}
	for _, m := range mrs {
		s.MRs[m.Ref] = m
	}
	return s
}

func topicMR(iid, commentTopic, author string) *MR {
	return &MR{Ref: "api!" + iid, Project: "g/api", IID: iid, commentTopic: commentTopic, commentTopicAuthor: author}
}

func TestTopicsImportOnceFromMyComments(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// A cached snapshot never imports: its MRs carry no comments.
	applyTopics(topicSnap(topicMR("1", "", "")), false)
	if _, exists, _ := readTopics(); exists {
		t.Fatal("no import from a cached snapshot")
	}
	// A partial or warned snapshot waits for a clean full one.
	warned := topicSnap(topicMR("1", "a", "me"))
	warned.Warnings = []string{"project x failed"}
	applyTopics(warned, true)
	if _, exists, _ := readTopics(); exists {
		t.Fatal("no import while a project failed to load")
	}

	mine, theirs := topicMR("1", "dark mode", "me"), topicMR("2", "other", "anna")
	applyTopics(topicSnap(mine, theirs), true)
	if mine.Topic != "dark mode" || theirs.Topic != "" {
		t.Fatalf("import: mine %q, theirs %q", mine.Topic, theirs.Topic)
	}
	got, exists, _ := readTopics()
	if !exists || len(got) != 1 || got["g/api!1"] != "dark mode" {
		t.Fatalf("file %v", got)
	}

	// After the import, comments are never read again for topics.
	again := topicMR("1", "newer comment", "me")
	applyTopics(topicSnap(again, topicMR("3", "x", "me")), true)
	if again.Topic != "dark mode" {
		t.Fatalf("the local file wins after import: %q", again.Topic)
	}
	if got, _, _ := readTopics(); len(got) != 1 {
		t.Fatalf("no second import: %v", got)
	}
}

func TestTopicPlanWritesOnlyTheFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := topicMR("7", "", "")
	p := PlanTopic(m, "dark mode")
	p.DryRun = true
	if err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if _, exists, _ := readTopics(); exists {
		t.Fatal("a dry run writes nothing")
	}
	p.DryRun = false
	if err := p.Run(); err != nil || topicOf(m) != "dark mode" {
		t.Fatalf("set: %v %q", err, topicOf(m))
	}
	if err := PlanTopic(m, "  ").Run(); err != nil || topicOf(m) != "" {
		t.Fatalf("an empty name removes the topic: %v %q", err, topicOf(m))
	}
}

func TestTopicsExportImportPrune(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := writeTopics(Topics{"g/api!1": "mine", "g/api!9": "old", "other/repo!3": "not read by mrdash"}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := exportTopics(&out); err != nil || !strings.Contains(out.String(), `"g/api!1":"mine"`) {
		t.Fatalf("export %q %v", out.String(), err)
	}
	added, kept, err := importTopics(strings.NewReader(`{"g/api!1":"theirs","g/api!2":"new","bad":"x","g/api!4":" "}`))
	if err != nil || added != 1 || kept != 1 {
		t.Fatalf("import: added %d kept %d %v", added, kept, err)
	}
	if _, _, err := importTopics(strings.NewReader(`[1]`)); err == nil {
		t.Fatal("a non-map file must fail")
	}
	snap := topicSnap(topicMR("1", "", ""), topicMR("2", "", ""))
	removed, err := pruneTopics(snap, true)
	if err != nil || strings.Join(removed, ",") != "g/api!9" {
		t.Fatalf("prune dry run: %v %v", removed, err)
	}
	if got, _, _ := readTopics(); len(got) != 4 {
		t.Fatalf("a dry run keeps all: %v", got)
	}
	if _, err := pruneTopics(snap, false); err != nil {
		t.Fatal(err)
	}
	got, _, _ := readTopics()
	if _, ok := got["g/api!9"]; ok || got["other/repo!3"] == "" || got["g/api!1"] != "mine" || got["g/api!2"] != "new" {
		t.Fatalf("after prune: %v", got)
	}
	if fi, _ := os.Stat(dir + "/mrdash/topics.json"); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestWriteAtomicLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.json")
	if err := writeAtomic(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(p, []byte("two")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	entries, _ := os.ReadDir(dir)
	fi, _ := os.Stat(p)
	if string(b) != "two" || len(entries) != 1 || fi.Mode().Perm() != 0o600 {
		t.Errorf("content %q, files %d, mode %v", b, len(entries), fi.Mode().Perm())
	}
}
