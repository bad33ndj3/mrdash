package main

import (
	"net"
	"net/http"
	"net/url"
)

// localOnly refuses requests that did not come from a page on this machine. The server listens
// on a loopback address, but any website in the user's browser can still send it requests
// (cross-site POST) or reach it under its own name (DNS rebinding). So the Host must be a
// loopback name, and a request that carries an Origin must come from a loopback origin too.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			http.Error(w, "mrdash only answers on localhost", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || !loopbackHost(u.Host) {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		// No framing by other sites (clickjacking on Apply/Merge).
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// maxBodyBytes caps a request body; the largest real one (a bulk of 50 refs) is a few kB.
const maxBodyBytes = 1 << 20

// loopbackHost reports whether hostport ("127.0.0.1:7420", "localhost", "[::1]:5173") names this machine.
func loopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
