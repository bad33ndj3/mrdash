package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// Server-sent events: GET /api/events tells an open page what changed. Every event carries the
// sync status (what runs, how the last check went); Data says the snapshot changed, with the refs
// that changed, and the page then reads /api/data (local, no GitLab call). A page that connects
// gets the status at once, and a check (see comeBackLocked). While no page listens, the poller
// sends nothing to GitLab.

type event struct {
	GeneratedAt string     `json:"generatedAt"`
	Data        bool       `json:"data"`
	Changed     []string   `json:"changed"`
	Sync        SyncStatus `json:"sync"`
}

// notifyLocked tells every listener the current status, and data: that s.snap changed (changed:
// the refs). It also wakes Get calls that wait. A slow listener misses nothing: it keeps one
// event with the newest status and all refs merged.
func (s *Store) notifyLocked(changed []string, data bool) {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
	ev := event{Data: data, Changed: changed, Sync: s.statusLocked()}
	if s.snap != nil {
		ev.GeneratedAt = s.snap.GeneratedAt
	}
	for ch := range s.subs {
		next := ev
		select {
		case old := <-ch:
			next.Data = old.Data || data
			next.Changed = append(slices.Clone(old.Changed), changed...)
		default:
		}
		ch <- next
	}
}

func (s *Store) Subscribe() (<-chan event, func()) {
	ch := make(chan event, 1)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[chan event]struct{}{}
	}
	s.subs[ch] = struct{}{}
	s.comeBackLocked()
	ev := event{Data: true, Sync: s.statusLocked()} // the page reads /api/data: it may have missed changes
	if s.snap != nil {
		ev.GeneratedAt = s.snap.GeneratedAt
	}
	select {
	case <-ch:
	default:
	}
	ch <- ev
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

const heartbeat = 15 * time.Second

func serveEvents(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		ch, done := store.Subscribe()
		defer done()
		fmt.Fprint(w, ": hello\n\n")
		flusher.Flush()
		beat := time.NewTicker(heartbeat)
		defer beat.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-beat.C:
				fmt.Fprint(w, ": ping\n\n")
			case ev := <-ch:
				raw, _ := json.Marshal(ev)
				fmt.Fprintf(w, "data: %s\n\n", raw)
			}
			flusher.Flush()
		}
	}
}
