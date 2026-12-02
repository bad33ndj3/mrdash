package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Server-sent events: GET /api/events tells an open page that the snapshot changed, with the refs
// that changed. The page then reads /api/data (local, no GitLab call). While no page listens, the
// poller sends nothing to GitLab; a page that connects makes it poll at once.

type event struct {
	GeneratedAt string   `json:"generatedAt"`
	Changed     []string `json:"changed"`
}

// notifyLocked tells every listener that s.snap changed. A slow listener misses nothing important:
// it keeps the newest event (with all refs merged) and reads /api/data anyway.
func (s *Store) notifyLocked(changed []string) {
	if s.snap == nil {
		return
	}
	for ch := range s.subs {
		ev := event{GeneratedAt: s.snap.GeneratedAt, Changed: changed}
		select {
		case old := <-ch:
			ev.Changed = append(old.Changed, changed...)
		default:
		}
		ch <- ev
	}
}

func (s *Store) Subscribe() (<-chan event, func()) {
	ch := make(chan event, 1)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[chan event]struct{}{}
	}
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	s.Kick()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

func (s *Store) loading() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running > 0
}

func (s *Store) listeners() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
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
