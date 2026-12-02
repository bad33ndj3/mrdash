package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

var testCfg = Config{Projects: []string{"a/b", "c/d"}, MergedDays: 30}

func testSnap(title string) *Snapshot {
	snap := &Snapshot{Me: "me", GeneratedAt: "2026-01-02T03:04:05Z", Projects: testCfg.Projects, MergedDays: testCfg.MergedDays,
		MRs:   map[string]*MR{"b!1": {Ref: "b!1", Project: "a/b", IID: "1", Title: title, Author: "me", Reviewers: []Reviewer{}, Groups: []Group{}, Status: Status{Key: "approval", Label: "Wacht op review", Actors: []string{}}}},
		Users: map[string]User{"me": {Username: "me", Name: "Me"}}, Warnings: []string{}}
	snap.Views = buildViews(snap)
	return snap
}

func TestCacheRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "mrdash", "snapshot.json")
	want := testSnap("Titel")
	if err := writeCache(path, want); err != nil {
		t.Fatal(err)
	}
	got, ok := readCache(path, testCfg, "me")
	if !ok {
		t.Fatal("cache niet gelezen")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip verschilt:\n got %+v\nwant %+v", got, want)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("bestand heeft rechten %v, wil 0600", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(path)); fi.Mode().Perm() != 0o700 {
		t.Errorf("map heeft rechten %v, wil 0700", fi.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*.tmp")); len(left) != 0 {
		t.Errorf("tijdelijk bestand blijft staan: %v", left)
	}
}

func TestReadCacheIgnoresBadFiles(t *testing.T) {
	dir := t.TempDir()
	if _, ok := readCache(filepath.Join(dir, "nope.json"), testCfg, ""); ok {
		t.Error("ontbrekend bestand gaf een snapshot")
	}
	corrupt := filepath.Join(dir, "corrupt.json")
	os.WriteFile(corrupt, []byte(`{"me": "me", "mrs": {`), 0o600)
	if _, ok := readCache(corrupt, testCfg, ""); ok {
		t.Error("kapot bestand gaf een snapshot")
	}
	empty := filepath.Join(dir, "empty.json")
	os.WriteFile(empty, []byte(`{}`), 0o600)
	if _, ok := readCache(empty, testCfg, ""); ok {
		t.Error("leeg object gaf een snapshot")
	}

	path := filepath.Join(dir, "snapshot.json")
	writeCache(path, testSnap("x"))
	for name, c := range map[string]struct {
		cfg Config
		me  string
	}{
		"andere projecten":  {Config{Projects: []string{"a/b"}, MergedDays: 30}, ""},
		"andere volgorde":   {Config{Projects: []string{"c/d", "a/b"}, MergedDays: 30}, ""},
		"andere mergedDays": {Config{Projects: testCfg.Projects, MergedDays: 7}, ""},
		"andere gebruiker":  {testCfg, "someone"},
	} {
		if _, ok := readCache(path, c.cfg, c.me); ok {
			t.Errorf("%s: cache had genegeerd moeten worden", name)
		}
	}
	if _, ok := readCache(path, testCfg, ""); !ok {
		t.Error("onbekende gebruiker mag de cache niet blokkeren")
	}
}

func TestCachePathFollowsXDG(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/x/cache")
	if got := cachePath(); got != "/x/cache/mrdash/snapshot.json" {
		t.Errorf("cachePath = %q", got)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "/h")
	if got := cachePath(); got != "/h/.cache/mrdash/snapshot.json" {
		t.Errorf("cachePath = %q", got)
	}
}
