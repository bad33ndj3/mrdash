package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Starting `glab api` per request costs a process, a config read and a new TLS connection. So
// mrdash asks glab once for its host and token and then talks to GitLab itself, over one HTTP
// client that keeps its connection open. The token stays in memory: never logged, never on disk.
// No token from glab, or a 401 even after asking again: every call goes through `glab api`.

// No redirects: GitLab's API does not redirect, and a redirect must never carry the token anywhere.
var httpClient = &http.Client{
	Timeout:       2 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var glabAuth struct {
	sync.Mutex
	host, token string
	asked, off  bool
}

// glabOut runs glab and returns its trimmed output, or "" when it fails.
func glabOut(args ...string) string {
	out, err := exec.Command("glab", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// glabToken asks glab for its host and token the first time, or again when refresh is set.
func glabToken(refresh bool) (host, token string) {
	glabAuth.Lock()
	defer glabAuth.Unlock()
	if glabAuth.off {
		return "", ""
	}
	if !glabAuth.asked || refresh {
		glabAuth.asked = true
		glabAuth.host = gitlabHost // config: host
		glabAuth.token = glabOut("config", "get", "token", "--host", glabAuth.host)
	}
	return glabAuth.host, glabAuth.token
}

// direct sends one request to https://<host>/api/<path> with glab's token. ok is false when it
// could not be tried or GitLab refused the token twice: the caller then uses `glab api`.
func direct(method, path string, body []byte) (raw []byte, err error, ok bool) {
	host, token := glabToken(false)
	for try := 0; token != "" && try < 2; try++ {
		raw, err = send(method, "https://"+host+"/api/"+path, token, body)
		if !isStatus(err, http.StatusUnauthorized) {
			return raw, err, true
		}
		old := token
		if host, token = glabToken(true); token == old {
			break
		}
	}
	if token != "" {
		glabAuth.Lock()
		glabAuth.off = true // the token glab gives does not work: leave the login to glab itself
		glabAuth.Unlock()
	}
	return nil, nil, false
}

type statusErr struct {
	code int
	msg  string
}

func (e *statusErr) Error() string { return e.msg }

func isStatus(err error, code int) bool {
	se, ok := err.(*statusErr)
	return ok && se.code == code
}

// send does one HTTP request; any non-2xx answer is an error that carries the status and body.
func send(method, url, token string, body []byte) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd) // #nosec G704 -- url is https://<configured GitLab host>/api/...
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := httpClient.Do(req) // #nosec G704 -- same: only the configured GitLab host
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, &statusErr{res.StatusCode, fmt.Sprintf("gitlab %s %s: HTTP %s: %s", method, strings.TrimPrefix(url, "https://"), res.Status, strings.TrimSpace(string(raw)))}
	}
	return raw, nil
}
