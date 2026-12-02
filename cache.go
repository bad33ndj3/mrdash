package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
)

// cachePath is where the last full snapshot is kept, so the next start has something to show
// at once: $XDG_CACHE_HOME/mrdash/snapshot.json, else ~/.cache/mrdash/snapshot.json.
func cachePath() string {
	dir := os.Getenv("XDG_CACHE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".cache")
	}
	return filepath.Join(dir, "mrdash", "snapshot.json")
}

// writeCache writes snap atomically (temp file, rename); dir 0700, file 0600.
func writeCache(path string, snap *Snapshot) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "snapshot-*.tmp") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if err := json.NewEncoder(tmp).Encode(snap); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// readCache returns the cached snapshot when it was made for the same projects and merged days
// (and the same user, when me is known). A missing, corrupt or foreign file is not an error: the
// cache is only a head start.
func readCache(path string, cfg Config, me string) (*Snapshot, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var snap Snapshot
	if json.Unmarshal(raw, &snap) != nil || snap.MRs == nil {
		return nil, false
	}
	if !slices.Equal(snap.Projects, cfg.Projects) || snap.MergedDays != cfg.MergedDays || (me != "" && snap.Me != me) {
		return nil, false
	}
	snap.Partial = false
	return &snap, true
}
