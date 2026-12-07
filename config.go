package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/BurntSushi/toml"
)

// Config is what mrdash reads at start. Each value comes from, lowest first: the built-in default,
// the config file ($XDG_CONFIG_HOME/mrdash/config.toml), an MRDASH_* env var, a flag (--addr).
// Source says per key where the value came from, for `mrdash config` and the Settings tab.
type Config struct {
	Host          string   `toml:"host" json:"host"`
	Projects      []string `toml:"projects" json:"projects"`
	TrainProjects []string `toml:"train_projects" json:"trainProjects"`
	MergedDays    int      `toml:"merged_days" json:"mergedDays"`
	RatePerMin    int      `toml:"rate_per_min" json:"ratePerMin"`
	Addr          string   `toml:"addr" json:"addr"`
	AutoUpdate    bool     `toml:"auto_update" json:"autoUpdate"`

	File       string            `toml:"-" json:"file"`       // the config file path
	FileExists bool              `toml:"-" json:"fileExists"` // false: only defaults and env
	Source     map[string]string `toml:"-" json:"source"`     // toml key -> "default", "file", "env MRDASH_X" or "flag --addr"
}

// Set by loadConfig, read where no Config is at hand.
var (
	trainProjects = map[string]bool{} // merge trains are a project setting GraphQL does not expose
	gitlabHost    = "gitlab.com"      // glab's token for this host; also the base for avatar paths
	fileRate      = -1                // rate_per_min from the file; -1 = not set (limit.go)
)

func configPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "mrdash", "config.toml"), nil
}

// errNoProjects: mrdash has no built-in project list; every team names its own.
var errNoProjects = errors.New("no projects configured: run `mrdash init` and list your GitLab projects in the file it writes (or set MRDASH_PROJECTS)")

// loadConfig reads defaults, then the file, then the env. Flags are applied by the caller.
func loadConfig() (Config, error) {
	c := Config{Host: "gitlab.com", MergedDays: 30, RatePerMin: defaultRatePerMin, Addr: "127.0.0.1:7420", AutoUpdate: true, Source: map[string]string{}}
	for _, k := range []string{"host", "projects", "train_projects", "merged_days", "rate_per_min", "addr", "auto_update"} {
		c.Source[k] = "default"
	}
	path, err := configPath()
	if err != nil {
		return c, err
	}
	c.File = path
	fileRate = -1
	if md, err := toml.DecodeFile(path, &c); err == nil {
		c.FileExists = true
		for _, k := range md.Keys() {
			c.Source[k.String()] = "file"
		}
		if und := md.Undecoded(); len(und) > 0 {
			return c, fmt.Errorf("%s: unknown key %q", path, und[0].String())
		}
		if md.IsDefined("rate_per_min") {
			fileRate = c.RatePerMin
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return c, fmt.Errorf("%s: %w", path, err)
	}

	str := func(key, env string, dst *string) {
		if v := os.Getenv(env); v != "" {
			*dst, c.Source[key] = v, "env "+env
		}
	}
	list := func(key, env string, dst *[]string) {
		if v, ok := os.LookupEnv(env); ok {
			*dst, c.Source[key] = splitList(v), "env "+env
		}
	}
	num := func(key, env string, dst *int) {
		if n, err := strconv.Atoi(os.Getenv(env)); err == nil && n >= 0 {
			*dst, c.Source[key] = n, "env "+env
		}
	}
	str("host", "MRDASH_GITLAB_HOST", &c.Host)
	list("projects", "MRDASH_PROJECTS", &c.Projects)
	list("train_projects", "MRDASH_TRAIN_PROJECTS", &c.TrainProjects)
	num("merged_days", "MRDASH_MERGED_DAYS", &c.MergedDays)
	num("rate_per_min", "MRDASH_RATE_PER_MIN", &c.RatePerMin) // limit.go also reads it live
	str("addr", "MRDASH_ADDR", &c.Addr)

	if v := os.Getenv("MRDASH_AUTO_UPDATE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			c.AutoUpdate, c.Source["auto_update"] = b, "env MRDASH_AUTO_UPDATE"
		}
	}

	trainProjects = map[string]bool{}
	for _, p := range c.TrainProjects {
		trainProjects[p] = true
	}
	gitlabHost = c.Host
	return c, nil
}

const configTemplate = `# mrdash config. Precedence, lowest first: this file < MRDASH_* env vars < flags (--addr).
# See the effective values and where they come from with: mrdash config

# The GitLab host that glab is logged in to (glab auth status).
host = "gitlab.com"

# Required: the GitLab projects your team works in (full paths).
projects = [
  # "acme/api",
  # "acme/web",
]

# Projects that use merge trains. GitLab's GraphQL API does not say, so list them here.
train_projects = [
  # "acme/api",
]

# How far back merged MRs count for topics, in days.
merged_days = 30

# GitLab requests per minute, shared by all mrdash processes. 0 turns the limit off.
rate_per_min = 30

# Where mrdash serve listens. Loopback only (127.0.0.1, ::1, localhost): the page acts with your GitLab login.
addr = "127.0.0.1:7420"

# Check GitHub for a new release every few hours, install it over this binary and restart serve.
auto_update = true
`

// initConfig writes the commented template, never over an existing file.
func initConfig() (string, error) {
	path, err := configPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return path, fmt.Errorf("%s already exists; edit it, or remove it first", path)
	}
	if err != nil {
		return path, err
	}
	if _, err := f.WriteString(configTemplate); err != nil {
		f.Close()
		return path, err
	}
	return path, f.Close()
}
