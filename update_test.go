package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, cur string
		want        bool
	}{
		{"0.2.0", "0.1.0", true}, {"0.1.10", "0.1.9", true}, {"1.0.0", "0.9.9", true},
		{"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false}, {"0.2.0", "dev", false}, {"junk", "0.1.0", false},
	} {
		if got := newer(c.latest, c.cur); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.latest, c.cur, got)
		}
	}
}

func TestRestartArgsDropsOpen(t *testing.T) {
	if got := restartArgs([]string{"mrdash", "serve", "--open", "--addr", "x"}); !slices.Equal(got, []string{"mrdash", "serve", "--addr", "x"}) {
		t.Errorf("got %v", got)
	}
}

// fakeRelease serves release v0.2.0 with a tar.gz holding `content` as the mrdash binary.
func fakeRelease(t *testing.T, content, sum string) {
	t.Helper()
	archive := fmt.Sprintf("mrdash_0.2.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	var buf []byte
	{
		var b bytesBuf
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		tw.WriteHeader(&tar.Header{Name: "README.md", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg})
		tw.Write([]byte("hi"))
		tw.WriteHeader(&tar.Header{Name: "mrdash", Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg})
		tw.Write([]byte(content))
		tw.Close()
		gz.Close()
		buf = b.b
	}
	if sum == "" {
		h := sha256.Sum256(buf)
		sum = hex.EncodeToString(h[:])
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"tag_name":"v0.2.0"}`) })
	mux.HandleFunc("/dl/v0.2.0/checksums.txt", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "%s  %s\n", sum, archive) })
	mux.HandleFunc("/dl/v0.2.0/"+archive, func(w http.ResponseWriter, r *http.Request) { w.Write(buf) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oldAPI, oldDL := releaseAPI, releaseDownload
	releaseAPI, releaseDownload = srv.URL+"/api", srv.URL+"/dl"
	t.Cleanup(func() { releaseAPI, releaseDownload = oldAPI, oldDL })
}

type bytesBuf struct{ b []byte }

func (b *bytesBuf) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }

func TestUpdateOnceInstalls(t *testing.T) {
	fakeRelease(t, "NEW BINARY", "")
	exe := filepath.Join(t.TempDir(), "mrdash")
	os.WriteFile(exe, []byte("old"), 0o755)
	v, err := updateOnce(context.Background(), "0.1.0", exe)
	if err != nil || v != "0.2.0" {
		t.Fatalf("v=%q err=%v", v, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "NEW BINARY" {
		t.Errorf("binary = %q", b)
	}
	if v, err := updateOnce(context.Background(), "0.2.0", exe); v != "" || err != nil {
		t.Errorf("current version must do nothing: %q %v", v, err)
	}
}

func TestUpdateOnceRejectsBadChecksum(t *testing.T) {
	fakeRelease(t, "EVIL", "deadbeef")
	exe := filepath.Join(t.TempDir(), "mrdash")
	os.WriteFile(exe, []byte("old"), 0o755)
	if _, err := updateOnce(context.Background(), "0.1.0", exe); err == nil {
		t.Fatal("expected a checksum error")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Errorf("binary changed despite bad checksum: %q", b)
	}
	if _, err := os.Stat(exe + ".new"); err == nil {
		t.Error("temp file left behind")
	}
}

func TestVersionInfo(t *testing.T) {
	fakeRelease(t, "x", "") // latest is v0.2.0
	old := version
	t.Cleanup(func() { version = old })

	version = "0.1.0"
	got := (&versionCache{}).info(context.Background(), true)
	if !got.Update || got.Latest != "0.2.0" || !got.AutoUpdate || got.ReleaseURL != "https://github.com/bad33ndj3/mrdash/releases/tag/v0.2.0" {
		t.Errorf("old build: %+v", got)
	}
	version = "0.2.0"
	if got := (&versionCache{}).info(context.Background(), false); got.Update || got.Latest != "" || got.Current != "0.2.0" {
		t.Errorf("current build: %+v", got)
	}
	version = ""
	if got := (&versionCache{}).info(context.Background(), false); got.Current != "dev" || got.Update || got.Repo == "" {
		t.Errorf("dev build must not ask GitHub: %+v", got)
	}
}
