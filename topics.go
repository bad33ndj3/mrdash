package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Topics are local, per person: $XDG_CONFIG_HOME/mrdash/topics.json maps "<project path>!<iid>"
// to a topic name. Nothing about topics goes to GitLab. The file is read on every use, so the
// CLI and a running server always see the same topics.
type Topics map[string]string

var topicsMu sync.Mutex

func topicsPath() (string, error) {
	p, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "topics.json"), nil
}

func topicKey(m *MR) string { return m.Project + "!" + m.IID }

// readTopics returns the topics and whether the file exists. No file means: never imported yet.
func readTopics() (Topics, bool, error) {
	p, err := topicsPath()
	if err != nil {
		return nil, false, err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return Topics{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	t := Topics{}
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, true, fmt.Errorf("%s: %w", p, err)
	}
	return t, true, nil
}

// writeTopics writes the whole file (0600, temp file plus rename).
func writeTopics(t Topics) error {
	p, err := topicsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(p, append(raw, '\n'))
}

// writeAtomic writes data to a fresh temp file (0600, random name) next to path, then renames it.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// setTopic stores one topic; an empty name removes it.
func setTopic(key, name string) error {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	t, _, err := readTopics()
	if err != nil {
		return err
	}
	if name = strings.TrimSpace(name); name == "" {
		delete(t, key)
	} else {
		t[key] = name
	}
	return writeTopics(t)
}

// applyTopics sets every MR's topic from the local file. The first time there is no file, a full
// snapshot without warnings first imports my own old topic comments (the <!-- mrdash:onderwerp -->
// marker), then the file exists and comments are never read for topics again.
// fromNotes says the MRs were just built from their notes (a full load), so an import can run.
// Only call it on MRs that no page reads yet.
func applyTopics(snap *Snapshot, fromNotes bool) {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	t, exists, err := readTopics()
	if err != nil {
		snap.Warnings = append(snap.Warnings, "topics: "+err.Error())
		return
	}
	if !exists && fromNotes && !snap.Partial && len(snap.Warnings) == 0 && snap.Me != "" {
		for _, m := range snap.MRs {
			if m.commentTopic != "" && m.commentTopicAuthor == snap.Me {
				t[topicKey(m)] = m.commentTopic
			}
		}
		if err := writeTopics(t); err != nil {
			snap.Warnings = append(snap.Warnings, "topics: "+err.Error())
		}
	}
	for _, m := range snap.MRs {
		m.Topic = t[topicKey(m)]
	}
}

// topicOf is the local topic of one MR.
func topicOf(m *MR) string {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	t, _, _ := readTopics()
	return t[topicKey(m)]
}

// ---- CLI: mrdash topics export|import|prune ----

func exportTopics(w io.Writer) error {
	topicsMu.Lock()
	t, _, err := readTopics()
	topicsMu.Unlock()
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(t)
}

// importTopics adds the topics from r; a topic you already have for an MR stays yours.
func importTopics(r io.Reader) (added, kept int, err error) {
	in := Topics{}
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return 0, 0, fmt.Errorf("not a topics file (want {\"project!iid\": \"topic\"}): %w", err)
	}
	topicsMu.Lock()
	defer topicsMu.Unlock()
	t, _, err := readTopics()
	if err != nil {
		return 0, 0, err
	}
	for k, v := range in {
		v = strings.TrimSpace(v)
		if _, _, ok := strings.Cut(k, "!"); !ok || v == "" {
			continue
		}
		if _, have := t[k]; have {
			kept++
			continue
		}
		t[k] = v
		added++
	}
	return added, kept, writeTopics(t)
}

// pruneTopics removes topics of MRs that are no longer in the snapshot (merged longer ago than
// MRDASH_MERGED_DAYS, or closed), only for the projects mrdash reads.
func pruneTopics(snap *Snapshot, dry bool) ([]string, error) {
	topicsMu.Lock()
	defer topicsMu.Unlock()
	t, _, err := readTopics()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, m := range snap.MRs {
		known[topicKey(m)] = true
	}
	removed := []string{}
	for k := range t {
		project, _, _ := strings.Cut(k, "!")
		for _, p := range snap.Projects {
			if p == project && !known[k] {
				removed = append(removed, k)
			}
		}
	}
	sort.Strings(removed)
	if dry || len(removed) == 0 {
		return removed, nil
	}
	for _, k := range removed {
		delete(t, k)
	}
	return removed, writeTopics(t)
}
