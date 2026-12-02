package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGlab points the config host at host and puts a `glab` on PATH that prints the content of
// tokenFile for `config get token`; any other call (glab api) prints "via-glab".
func fakeGlab(t *testing.T, host, tokenFile string) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in\n\"config get host\") echo " + host + ";;\n\"config get token\"*) cat " + tokenFile + ";;\n*) echo via-glab;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("MRDASH_GRAPHQL_URL", "")
	glabAuth.asked, glabAuth.off, glabAuth.token = false, false, ""
	oldHost := gitlabHost
	gitlabHost = host
	t.Cleanup(func() { glabAuth.asked, glabAuth.off, glabAuth.token, gitlabHost = false, false, "", oldHost })
}

func TestDirectUsesGlabTokenAndAsksAgainOn401(t *testing.T) {
	good := "good-token"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+good {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"data":{"ok":true}}`))
	}))
	defer srv.Close()
	old := httpClient
	httpClient = srv.Client()
	defer func() { httpClient = old }()
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte("expired-token\n"), 0o600)
	fakeGlab(t, strings.TrimPrefix(srv.URL, "https://"), tokenFile)

	// First token is refused and glab still gives the same one: fall back to glab api, for good.
	raw, err := postNow([]byte(`{}`))
	if err != nil || strings.TrimSpace(string(raw)) != "via-glab" {
		t.Fatalf("want the glab fallback, got %q, %v", raw, err)
	}
	// A new login: glab gives a new token, which a fresh process (asked=false) would use directly.
	os.WriteFile(tokenFile, []byte(good+"\n"), 0o600)
	glabAuth.asked, glabAuth.off = false, false
	raw, err = postNow([]byte(`{}`))
	if err != nil || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("want a direct answer, got %q, %v", raw, err)
	}
	// The token goes stale while running: one 401, ask glab again, retry with the new token.
	glabAuth.token = "stale"
	raw, err = postNow([]byte(`{}`))
	if err != nil || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("want a retry with the new token, got %q, %v", raw, err)
	}
}

func TestDirectErrorsCarryStatusNotToken(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"message":"429 Too Many Requests"}`))
	}))
	defer srv.Close()
	old := httpClient
	httpClient = srv.Client()
	defer func() { httpClient = old }()
	_, err := send("POST", srv.URL+"/api/graphql", "secret-token", []byte(`{}`))
	if err == nil || !isRateLimited(err, nil) {
		t.Fatalf("a 429 must be an error the limiter sees: %v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatal("the token must never be in an error")
	}
}
