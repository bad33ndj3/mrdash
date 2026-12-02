package main

import (
	"errors"
	"math/rand/v2"
	"strings"
	"time"
)

// GitLab answers HTTP 503 "Request timed out. Please try a less complex query or a smaller set
// of records." when one read is too heavy for it (a busy project: many MRs with many notes).
// Reads then retry with a smaller request: a paged list halves its page, an iid batch splits in
// two. Every retry goes through post, so it waits its turn in the shared rate limiter. Writes
// never use this: a timed-out mutation may have been applied.

// retryBackoff is the base wait before a retry; the real wait is 1x to 1.5x this (jitter).
var retryBackoff = 1500 * time.Millisecond

const minPage = 5 // a page is never made smaller than this

// isOverloaded reports a GitLab timeout: HTTP 503/504 or the "less complex query" message.
func isOverloaded(err error) bool {
	if err == nil {
		return false
	}
	var se *statusErr
	if errors.As(err, &se) && (se.code == 503 || se.code == 504) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "timed out") || strings.Contains(s, "less complex query")
}

func backoff() {
	time.Sleep(retryBackoff + time.Duration(rand.Int64N(int64(retryBackoff/2)+1))) // #nosec G404 -- jitter, not security
}

// splitRetry runs f on the iids. On a GitLab timeout it waits, then runs each half on its own
// (recursively); a single iid gets one plain retry. Only the part that fails ends in the error.
func splitRetry(iids []string, f func([]string) error) error {
	err := f(iids)
	if !isOverloaded(err) {
		return err
	}
	backoff()
	if len(iids) == 1 {
		return f(iids)
	}
	mid := len(iids) / 2
	return errors.Join(splitRetry(iids[:mid], f), splitRetry(iids[mid:], f))
}

// warnText is the short line the page shows for a project that did not load completely.
func warnText(project string, err error) string {
	if isOverloaded(err) {
		return project + ": GitLab timed out (retried with smaller requests); press Refresh to try again"
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
