# Configuration

mrdash has no built-in project list. The first start without one says so; then:

```sh
mrdash init      # writes ~/.config/mrdash/config.toml (or $XDG_CONFIG_HOME/mrdash/config.toml) with comments
$EDITOR ~/.config/mrdash/config.toml
mrdash config    # the effective settings as JSON, and where each one comes from
```

```toml
host = "gitlab.com"                                   # the GitLab host glab is logged in to
projects = ["mygroup/api", "mygroup/web"]             # required: full project paths
train_projects = ["mygroup/api"]                      # projects that use merge trains
merged_days = 30                                      # how far back merged MRs count for topics
rate_per_min = 30                                     # GitLab requests per minute, all mrdash processes together; 0 = no limit
addr = "127.0.0.1:7420"                               # where mrdash serve listens; loopback only
auto_update = true                                    # serve installs new GitHub releases and restarts itself
```

Precedence, lowest first: built-in default, then the config file, then an env var, then a flag.

| Key | Env var | Flag |
| --- | --- | --- |
| `host` | `MRDASH_GITLAB_HOST` | |
| `projects` | `MRDASH_PROJECTS` (comma-separated) | |
| `train_projects` | `MRDASH_TRAIN_PROJECTS` (comma-separated) | |
| `merged_days` | `MRDASH_MERGED_DAYS` | |
| `rate_per_min` | `MRDASH_RATE_PER_MIN` | |
| `addr` | `MRDASH_ADDR` | `--addr` |
| `auto_update` | `MRDASH_AUTO_UPDATE` (`0` = off) | |

GitLab's GraphQL API does not say whether a project uses merge trains, so list those yourself. An unknown key in the file is an error, so a typo does not go unnoticed. The Settings tab shows the same values read-only; change the file and restart `mrdash serve`.
