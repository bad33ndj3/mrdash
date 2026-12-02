package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configEnv isolates XDG_CONFIG_HOME and clears every MRDASH_* setting.
func configEnv(t *testing.T) string {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	for _, k := range []string{"MRDASH_GITLAB_HOST", "MRDASH_PROJECTS", "MRDASH_TRAIN_PROJECTS", "MRDASH_MERGED_DAYS", "MRDASH_RATE_PER_MIN", "MRDASH_ADDR"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Cleanup(func() { fileRate, gitlabHost = -1, "gitlab.com" })
	return filepath.Join(dir, "mrdash", "config.toml")
}

func TestConfigDefaultsWithoutFile(t *testing.T) {
	configEnv(t)
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.FileExists || len(c.Projects) != 0 || c.Host != "gitlab.com" || c.Addr != "127.0.0.1:7420" || c.MergedDays != 30 || c.Source["projects"] != "default" {
		t.Errorf("defaults: %+v", c)
	}
}

func TestInitWritesTemplateOnce(t *testing.T) {
	path := configEnv(t)
	got, err := initConfig()
	if err != nil || got != path {
		t.Fatalf("init: %q %v", got, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	c, err := loadConfig() // the template parses, and its projects are only comments
	if err != nil || !c.FileExists || len(c.Projects) != 0 || c.Source["host"] != "file" {
		t.Errorf("template: %+v %v", c, err)
	}
	if _, err := initConfig(); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second init must refuse, got %v", err)
	}
}

func TestConfigPrecedenceFileThenEnv(t *testing.T) {
	path := configEnv(t)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(`host = "gitlab.example.com"
projects = ["acme/api", "acme/web"]
train_projects = ["acme/api"]
merged_days = 7
rate_per_min = 12
`), 0o600)
	t.Setenv("MRDASH_MERGED_DAYS", "14")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.Projects, ",") != "acme/api,acme/web" || c.Source["projects"] != "file" {
		t.Errorf("projects from file: %v %q", c.Projects, c.Source["projects"])
	}
	if c.MergedDays != 14 || c.Source["merged_days"] != "env MRDASH_MERGED_DAYS" {
		t.Errorf("env beats file: %d %q", c.MergedDays, c.Source["merged_days"])
	}
	if c.Addr != "127.0.0.1:7420" || c.Source["addr"] != "default" {
		t.Errorf("addr: %q %q", c.Addr, c.Source["addr"])
	}
	if !trainProjects["acme/api"] || trainProjects["acme/web"] || gitlabHost != "gitlab.example.com" || absAvatar("/a.png") != "https://gitlab.example.com/a.png" {
		t.Errorf("globals: trains %v host %q", trainProjects, gitlabHost)
	}
	if rate, _ := limitConfig(); rate != 12 {
		t.Errorf("rate_per_min from file: %d", rate)
	}
}

func TestConfigRefusesUnknownKeyAndBadToml(t *testing.T) {
	path := configEnv(t)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("project = [\"typo\"]\n"), 0o600)
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), `"project"`) {
		t.Errorf("unknown key: %v", err)
	}
	os.WriteFile(path, []byte("projects = [\n"), 0o600)
	if _, err := loadConfig(); err == nil {
		t.Error("broken TOML must be an error")
	}
}

func TestServeWithoutProjectsSaysRunInit(t *testing.T) {
	configEnv(t)
	err := run([]string{"serve"})
	if err == nil || !strings.Contains(err.Error(), "mrdash init") {
		t.Errorf("got %v", err)
	}
}

func TestHelpPrintsUsage(t *testing.T) {
	for _, a := range []string{"help", "-h", "--help"} {
		if err := run([]string{a}); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
}
