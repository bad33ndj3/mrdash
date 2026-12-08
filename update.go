package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// version is set by goreleaser (-X main.version=...). A `go install` build reads it from the module
// version instead; a source build has neither and is "dev", which never updates itself.
var version string

const (
	updateRepo     = "bad33ndj3/mrdash"
	updateInterval = 6 * time.Hour
	maxDownload    = 100 << 20
)

// Where releases come from; tests point these at a fake server.
var (
	releaseAPI      = "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	releaseDownload = "https://github.com/" + updateRepo + "/releases/download"
	updateClient    = &http.Client{Timeout: 2 * time.Minute}
)

func currentVersion() string {
	v := strings.TrimPrefix(version, "v")
	if v == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			v = strings.TrimPrefix(bi.Main.Version, "v")
		}
	}
	if _, ok := parseVersion(v); !ok {
		return "dev"
	}
	return v
}

// parseVersion reads "1.2.3" (a pre-release suffix such as -rc1 or +dirty is ignored).
func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// newer reports whether latest is a higher version than current.
func newer(latest, current string) bool {
	l, ok1 := parseVersion(latest)
	c, ok2 := parseVersion(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func updateGet(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := updateClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// updateOnce installs the latest release over exe when it is newer than current. It reports the
// new version, or "" when there is nothing to do. The archive must match checksums.txt.
func updateOnce(ctx context.Context, current, exe string) (string, error) {
	body, err := updateGet(ctx, releaseAPI)
	if err != nil {
		return "", err
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	err = json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&rel)
	body.Close()
	if err != nil {
		return "", err
	}
	latest := strings.TrimPrefix(rel.Tag, "v")
	if !newer(latest, current) {
		return "", nil
	}
	archive := fmt.Sprintf("mrdash_%s_%s_%s.tar.gz", latest, runtime.GOOS, runtime.GOARCH)
	base := releaseDownload + "/" + rel.Tag + "/"

	sums, err := updateGet(ctx, base+"checksums.txt")
	if err != nil {
		return "", err
	}
	sumText, err := io.ReadAll(io.LimitReader(sums, 1<<20))
	sums.Close()
	if err != nil {
		return "", err
	}
	want := ""
	for _, line := range strings.Split(string(sumText), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == archive {
			want = f[0]
		}
	}
	if want == "" {
		return "", fmt.Errorf("no checksum for %s in release %s", archive, rel.Tag)
	}

	tgz, err := updateGet(ctx, base+archive)
	if err != nil {
		return "", err
	}
	defer tgz.Close()
	h := sha256.New()
	src := io.TeeReader(io.LimitReader(tgz, maxDownload), h)
	gz, err := gzip.NewReader(src)
	if err != nil {
		return "", err
	}
	tmp := exe + ".new"
	if err := extractBinary(tar.NewReader(gz), tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	_, _ = io.Copy(io.Discard, src) // the rest of the stream, so the hash covers all of it
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(tmp)
		return "", fmt.Errorf("checksum mismatch for %s", archive)
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return latest, nil
}

// extractBinary writes the "mrdash" entry of the archive to dst (0700).
func extractBinary(tr *tar.Reader, dst string) error {
	for {
		hd, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("no mrdash binary in the archive")
		}
		if err != nil {
			return err
		}
		if filepath.Base(hd.Name) != "mrdash" || hd.Typeflag != tar.TypeReg {
			continue
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700) // #nosec G302 -- the binary must be executable, owner only
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, io.LimitReader(tr, maxDownload)); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
}

// runUpdater checks for a new release now and then, and restarts serve into the new binary.
// release drops the serve lock first, so the new process can take it. Never returns while idle.
func runUpdater(ctx context.Context, release func()) {
	cur := currentVersion()
	if cur == "dev" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return
	}
	for wait := time.Minute; ; wait = updateInterval {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		v, err := updateOnce(ctx, cur, exe)
		if err != nil {
			log.Printf("update check: %v", err)
			continue
		}
		if v == "" {
			continue
		}
		log.Printf("updated mrdash %s -> %s, restarting", cur, v)
		release()
		err = syscall.Exec(exe, restartArgs(os.Args), os.Environ())
		log.Printf("restart failed: %v (exit; a service manager will start the new version)", err)
		os.Exit(1)
	}
}

// restartArgs drops --open: a restart must not open the browser again.
func restartArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a != "--open" && a != "-open" {
			out = append(out, a)
		}
	}
	return out
}
