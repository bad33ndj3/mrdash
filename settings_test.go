package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSettingsRoundTripAndXDG(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	// Missing file: defaults, not an error.
	w := httptest.NewRecorder()
	handleGetSettings(w, httptest.NewRequest("GET", "/api/settings", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"groupBy":{}`) {
		t.Fatalf("default: %d %s", w.Code, w.Body)
	}

	body := `{"tab":"review","groupBy":{"mine":"status"},"collapsed":{"mine":["status:draft"]}}`
	w = httptest.NewRecorder()
	handlePutSettings(w, httptest.NewRequest("PUT", "/api/settings", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "mrdash", "settings.json")); err != nil {
		t.Fatalf("file not at $XDG_CONFIG_HOME/mrdash: %v", err)
	}

	s, err := loadSettings() // a fresh read, as after a restart
	if err != nil || s.Tab != "review" || s.GroupBy["mine"] != "status" || !slices.Equal(s.Collapsed["mine"], []string{"status:draft"}) {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestSettingsRejectsUnknownFields(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	w := httptest.NewRecorder()
	handlePutSettings(w, httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{"token":"geheim"}`)))
	if w.Code != 400 {
		t.Fatalf("want 400, got %d", w.Code)
	}
}
