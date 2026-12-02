package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalOnly(t *testing.T) {
	h := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	cases := []struct {
		name, host, origin string
		want               int
	}{
		{"page on loopback", "127.0.0.1:7420", "http://127.0.0.1:7420", 200},
		{"CLI, no origin", "127.0.0.1:7420", "", 200},
		{"vite dev server", "localhost:7420", "http://localhost:5173", 200},
		{"ipv6 loopback", "[::1]:7420", "", 200},
		{"other website posts", "127.0.0.1:7420", "https://evil.example", 403},
		{"DNS rebinding", "evil.example:7420", "", 403},
		{"opaque origin", "127.0.0.1:7420", "null", 403},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/api/action", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestLocalOnlyHeadersAndBodyLimit(t *testing.T) {
	var readErr error
	h := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, readErr = io.ReadAll(r.Body)
	}))
	r := httptest.NewRequest("POST", "/api/action", strings.NewReader(strings.Repeat("x", maxBodyBytes+1)))
	r.Host = "127.0.0.1:7420"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("anti-framing headers missing: %v", w.Header())
	}
	if readErr == nil {
		t.Error("a body over maxBodyBytes must fail to read")
	}
}

func TestServeRefusesNonLoopbackAddr(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:7420", ":7420", "192.168.1.5:7420"} {
		err := serve(&Store{}, addr, false)
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Errorf("%s: got %v", addr, err)
		}
	}
}

func TestHTTPClientNeverFollowsRedirects(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect followed, Authorization %q", r.Header.Get("Authorization"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Authorization", "Bearer secret")
	res, err := httpClient.Do(req)
	if err != nil || res.StatusCode != http.StatusFound {
		t.Fatalf("want the 302 itself, got %v %v", res, err)
	}
	res.Body.Close()
}
