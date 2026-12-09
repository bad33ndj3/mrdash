package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// AuditEntry is one line of audit.jsonl: a real write that succeeded.
type AuditEntry struct {
	Time    string `json:"time"`
	User    string `json:"user"`
	Ref     string `json:"ref"`
	Action  string `json:"action"` // claim, set, handover, remove, topic, merge, merge_train, automerge_on, automerge_off, retry, rebase, ready
	Summary string `json:"summary"`
	Before  any    `json:"before"` // reviewer usernames, the topic, or a short state ("draft", "auto-merge off")
	After   any    `json:"after"`
}

var auditMu sync.Mutex

func auditPath() (string, error) {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "mrdash", "audit.jsonl"), nil
}

// writeAudit appends one line for a successful, real write. Dry runs write nothing.
func writeAudit(user string, p *Plan) error {
	if p.DryRun {
		return nil
	}
	path, err := auditPath()
	if err != nil {
		return err
	}
	line, err := json.Marshal(AuditEntry{Time: time.Now().Format(time.RFC3339), User: user, Ref: p.Ref, Action: p.Action,
		Summary: p.Summary, Before: p.Before, After: p.After})
	if err != nil {
		return err
	}
	auditMu.Lock()
	defer auditMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// readAudit returns at most n entries, newest first. No file means an empty list.
func readAudit(n int) ([]AuditEntry, error) {
	path, err := auditPath()
	if err != nil {
		return nil, err
	}
	auditMu.Lock()
	defer auditMu.Unlock()
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []AuditEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries := []AuditEntry{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e AuditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil { // skip a damaged line
			entries = append(entries, e)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(entries)
	if n > 0 && len(entries) > n {
		entries = entries[:n]
	}
	return entries, nil
}
