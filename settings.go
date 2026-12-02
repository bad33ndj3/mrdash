package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// Settings are the UI choices that survive a restart and a browser change.
// No secrets: only tab, group-by per view and collapsed groups.
type Settings struct {
	Tab       string              `json:"tab"`
	GroupBy   map[string]string   `json:"groupBy"`   // view -> none|author|reviewer|repo|topic|status
	Collapsed map[string][]string `json:"collapsed"` // view -> "<groupBy>:<group key>" of groups toggled away from their default (open or folded)
	Filters   map[string]string   `json:"filters"`   // view -> status key shown ("" = all)
	Repos     map[string]RepoList `json:"repos"`     // view -> project paths shown (empty = all)
}

// RepoList is the set of repos shown in one view. Older settings.json files stored one path as a
// string ("" = all): that still loads.
type RepoList []string

func (r *RepoList) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*r = RepoList{}
		if one != "" {
			*r = RepoList{one}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*r = many
	return nil
}

const maxSettingsBytes = 64 << 10

var settingsMu sync.Mutex

// settingsPath is $XDG_CONFIG_HOME/mrdash/settings.json, else ~/.config/mrdash/settings.json.
func settingsPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "mrdash", "settings.json"), nil
}

func normalize(s *Settings) {
	if s.GroupBy == nil {
		s.GroupBy = map[string]string{}
	}
	if s.Filters == nil {
		s.Filters = map[string]string{}
	}
	if s.Repos == nil {
		s.Repos = map[string]RepoList{}
	}
	if s.Collapsed == nil {
		s.Collapsed = map[string][]string{}
	}
}

func loadSettings() (Settings, error) {
	var s Settings
	p, err := settingsPath()
	if err != nil {
		return s, err
	}
	settingsMu.Lock()
	defer settingsMu.Unlock()
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		normalize(&s)
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	normalize(&s)
	return s, nil
}

// saveSettings writes via a temp file and rename, so a crash never leaves half a file.
func saveSettings(s Settings) error {
	normalize(&s)
	p, err := settingsPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func handleGetSettings(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings()
	reply(w, s, err)
}

func handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var s Settings
	dec := json.NewDecoder(io.LimitReader(r.Body, maxSettingsBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	if err := saveSettings(s); err != nil {
		reply(w, nil, err)
		return
	}
	normalize(&s)
	reply(w, s, nil)
}
