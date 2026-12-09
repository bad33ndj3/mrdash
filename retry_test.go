package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// busyGitLab answers like gitlab.com for a heavy project: HTTP 503 "Request timed out" when one
// query asks for more than maxPage MRs. Pages of `total` merged MRs; notes/chunk queries by iid.
func busyGitLab(t *testing.T, total, maxPage int, calls *atomic.Int32) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("MRDASH_RATE_PER_MIN", "6000")
	old := retryBackoff
	retryBackoff = time.Millisecond
	t.Cleanup(func() { retryBackoff = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Query     string
			Variables map[string]any
		}
		json.Unmarshal(b, &req)
		num := func(k string) int { f, _ := req.Variables[k].(float64); return int(f) }
		iids, _ := req.Variables["iids"].([]any)
		size := num("first")
		if size == 0 {
			size = len(iids)
		}
		if size > maxPage {
			w.WriteHeader(503)
			io.WriteString(w, `{"errors":[{"message":"Request timed out. Please try a less complex query or a smaller set of records."}]}`)
			return
		}
		var nodes []string
		after, _ := strconv.Atoi(fmt.Sprint(req.Variables["after"]))
		hasNext := false
		if len(iids) > 0 {
			for _, i := range iids {
				nodes = append(nodes, fmt.Sprintf(`{"iid":%q,"notes":{"nodes":[]},"comments":{"nodes":[]}}`, i))
			}
		} else {
			end := min(after+size, total)
			for i := after; i < end; i++ {
				nodes = append(nodes, fmt.Sprintf(`{"iid":"%d"}`, i+1))
			}
			hasNext = end < total
		}
		fmt.Fprintf(w, `{"data":{"project":{"mergeRequests":{"pageInfo":{"hasNextPage":%v,"endCursor":"%d"},"nodes":[%s]}}}}`,
			hasNext, min(after+size, total), strings.Join(nodes, ","))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MRDASH_GRAPHQL_URL", srv.URL)
}

// A 503 on a page of 50 merged MRs: the page is halved until GitLab accepts it, nothing is lost.
func TestFetchMRsHalvesPageOn503(t *testing.T) {
	var calls atomic.Int32
	busyGitLab(t, 86, 12, &calls)
	got, err := fetchMRs(context.Background(), "g/p", mergedMRsQuery, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 86 {
		t.Fatalf("got %d MRs, want 86", len(got))
	}
}

// A batch of 25 iids that is too heavy is split in halves; every iid still comes back.
func TestFetchNotesSplitsBatchOn503(t *testing.T) {
	var calls atomic.Int32
	busyGitLab(t, 0, 7, &calls)
	iids := make([]string, 25)
	for i := range iids {
		iids[i] = strconv.Itoa(i + 1)
	}
	got, err := fetchNotes(context.Background(), "g/p", iids)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 25 {
		t.Fatalf("got notes for %d MRs, want 25", len(got))
	}
}

// When GitLab times out whatever we do, the error stays: one project fails, with a short warning.
func TestFetchMRsGivesUpAtMinimumPage(t *testing.T) {
	var calls atomic.Int32
	busyGitLab(t, 86, 0, &calls) // always 503
	_, err := fetchMRs(context.Background(), "g/p", mergedMRsQuery, 50, nil)
	if !isOverloaded(err) {
		t.Fatalf("want a timeout error, got %v", err)
	}
	if n := calls.Load(); n > 8 { // 50,25,12,6,5,5 + a retry: bounded, no endless loop
		t.Fatalf("%d calls: retries are not bounded", n)
	}
	if w := warnText("g/p", err); len(w) > 120 || strings.Contains(w, "{") {
		t.Fatalf("warning too long or raw: %q", w)
	}
}

func TestIsOverloaded(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&statusErr{503, "x"}, true},
		{&statusErr{504, "x"}, true},
		{&statusErr{401, "x"}, false},
		{fmt.Errorf("graphql: Request timed out"), true},
		{fmt.Errorf("wrapped: %w", &statusErr{503, "x"}), true},
		{fmt.Errorf("nope"), false},
		{nil, false},
	} {
		if got := isOverloaded(c.err); got != c.want {
			t.Errorf("%v: got %v", c.err, got)
		}
	}
}
