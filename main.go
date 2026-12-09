// Command mrdash shows the team's open GitLab MRs: who reviews, what each MR needs, and topics.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"
)

//go:embed all:web/dist
var dist embed.FS

// The agent skill ships inside the binary, so `mrdash skill` always matches this version.
//
//go:embed .claude/skills/mrdash/SKILL.md
var skillMD string

const usage = `mrdash: MR review dashboard (GitLab login via glab)

  mrdash init                                       (writes a commented config file to fill in)
  mrdash config                                     (effective settings and where each comes from, JSON)
  mrdash skill                                      (the agent skill, SKILL.md, for ~/.claude/skills/mrdash/)
  mrdash serve [--addr 127.0.0.1:7420] [--open]
  mrdash autostart on|off                           (start serve at login, restart it when it stops)
  mrdash version
  mrdash view <mine|review|people|topics|claimable|all>
  mrdash claim <ref> [--group G] [--dry-run]
  mrdash claim --mr <ref> --mr <ref> [--group G] [--dry-run]   (bulk: JSON with plans, skipped, failed)
  mrdash reviewer set <ref> --group G --user U [--dry-run]
  mrdash reviewer handover <ref> --from X --to Y [--dry-run]
  mrdash reviewer remove <ref> --user X [--dry-run]
  mrdash topic set <ref> <name> [--dry-run]         (local only; an empty name removes it; "onderwerp set" works too)
  mrdash topic set --mr <ref> --mr <ref> <name> [--dry-run]       (bulk)
  mrdash topics export                              (your topics.json as JSON on stdout)
  mrdash topics import <file>                       (adds topics you do not have yet; yours stay)
  mrdash topics prune [--dry-run]                   (drops topics of MRs that are closed or merged long ago)
  mrdash merge <ref> [--train] [--dry-run] [--yes]  (without --dry-run, --yes is required; AI agents never merge)
  mrdash automerge on|off <ref> [--dry-run]
  mrdash automerge on|off --mr <ref> --mr <ref> [--dry-run]       (bulk)
  mrdash retry <ref> [--dry-run]                    (retry the failed jobs of the pipeline)
  mrdash retry --mr <ref> --mr <ref> [--dry-run]                  (bulk)
  mrdash rebase <ref> [--dry-run]
  mrdash ready <ref> [--dry-run]                    (draft to ready, own MR only)
  mrdash draft <ref> [--dry-run]                    (back to draft, own MR only)
  mrdash draft --mr <ref> --mr <ref> [--dry-run]                  (bulk)
  mrdash copy --person <username>                   (open MRs of that reviewer as plain text, by status)
  mrdash copy --mr <ref> --mr <ref>                 (those MRs as plain text, by status)
  mrdash audit [--n 50]                             (latest real writes, newest first, JSON)

<ref> is "api!42" or "acme/api!42".
Bulk (--mr, max 50): only claim, topic, automerge, retry and draft. Merging is never bulk.
Topics live in $XDG_CONFIG_HOME/mrdash/topics.json (else ~/.config/mrdash/topics.json), never in GitLab.
Config: $XDG_CONFIG_HOME/mrdash/config.toml (else ~/.config/mrdash/config.toml); mrdash init writes one.
Precedence, lowest first: default < config file < env < flag. Env: MRDASH_GITLAB_HOST, MRDASH_PROJECTS,
MRDASH_TRAIN_PROJECTS (comma-separated paths), MRDASH_MERGED_DAYS, MRDASH_RATE_PER_MIN, MRDASH_ADDR,
MRDASH_AUTO_UPDATE (serve checks GitHub releases every 6 h and restarts into a new one; 0 turns it off).
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "mrdash:", err)
		os.Exit(1)
	}
}

// parse lets flags appear before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(usage)
		return nil
	}
	cmd, rest := args[0], args[1:]
	if cmd == "skill" {
		fmt.Print(skillMD)
		return nil
	}
	if cmd == "version" {
		fmt.Println(currentVersion())
		return nil
	}
	if cmd == "autostart" {
		if len(rest) != 1 || (rest[0] != "on" && rest[0] != "off") {
			return fmt.Errorf("usage: mrdash autostart on|off")
		}
		return autostart(rest[0] == "on")
	}
	if cmd == "init" {
		path, err := initConfig()
		if err != nil {
			return err
		}
		fmt.Printf("wrote %s: list your projects there, then run mrdash serve --open\n", path)
		return nil
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	store := &Store{cfg: cfg}
	if cmd == "onderwerp" { // the old Dutch name still works
		cmd = "topic"
	}
	if (cmd == "reviewer" || cmd == "topic" || cmd == "automerge" || cmd == "topics") && len(rest) > 0 {
		cmd, rest = cmd+" "+rest[0], rest[1:]
	}
	fl := flag.NewFlagSet(cmd, flag.ExitOnError)
	dry := fl.Bool("dry-run", false, "show the GitLab mutation without writing")
	addr := fl.String("addr", "", "address for serve (overrides config addr)")
	open := fl.Bool("open", false, "open the browser")
	group := fl.String("group", "", "codeowner group (approval rule)")
	user := fl.String("user", "", "username")
	from := fl.String("from", "", "current reviewer")
	to := fl.String("to", "", "new reviewer")
	person := fl.String("person", "", "username for copy")
	var mrs []string
	fl.Func("mr", "MR ref; repeatable (copy, or bulk: claim, topic set, automerge, retry)", func(v string) error {
		mrs = append(mrs, v)
		return nil
	})
	train := fl.Bool("train", false, "merge: through the merge train")
	yes := fl.Bool("yes", false, "merge: really merge (humans only)")
	n := fl.Int("n", 50, "number of audit lines")
	pos, err := parse(fl, rest)
	if err != nil {
		return err
	}
	if *addr != "" {
		store.cfg.Addr, store.cfg.Source["addr"] = *addr, "flag --addr"
	}
	need := func(n int) error {
		if len(pos) < n {
			return fmt.Errorf("too few arguments\n\n%s", usage)
		}
		return nil
	}

	switch cmd {
	case "topics export":
		return exportTopics(os.Stdout)
	case "topics import":
		if err := need(1); err != nil {
			return err
		}
		f, err := os.Open(pos[0]) // #nosec G703 -- the user names the file to import on their own CLI
		if err != nil {
			return err
		}
		defer f.Close()
		added, kept, err := importTopics(f)
		if err != nil {
			return err
		}
		return printJSON(map[string]int{"added": added, "kept": kept})
	case "topics prune":
		snap, err := store.Get(true)
		if err != nil {
			return err
		}
		removed, err := pruneTopics(snap, *dry)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{"removed": removed, "dryRun": *dry})
	case "audit":
		entries, err := readAudit(*n)
		if err != nil {
			return err
		}
		return printJSON(entries)
	case "config":
		return printJSON(store.cfg)
	case "serve":
		if len(store.cfg.Projects) == 0 {
			return errNoProjects
		}
		return serve(store, store.cfg.Addr, *open)
	case "view":
		if err := need(1); err != nil {
			return err
		}
		snap, err := cliSnapshot(store)
		if err != nil {
			return err
		}
		return printJSON(viewJSON(snap, pos[0]))
	case "copy":
		if *person == "" && len(mrs) == 0 {
			return fmt.Errorf("--person or --mr is missing\n\n%s", usage)
		}
		snap, err := cliSnapshot(store)
		if err != nil {
			return err
		}
		var text string
		if len(mrs) > 0 {
			text, err = mrsCopyText(snap, mrs)
		} else {
			text, err = personCopyText(snap, *person)
		}
		fmt.Print(text)
		return err
	case "claim", "reviewer set", "reviewer handover", "reviewer remove", "topic set", "merge", "automerge on", "automerge off", "retry", "rebase", "ready", "draft":
		if len(mrs) > 0 {
			return runBulk(store, cmd, mrs, pos, *group, *dry)
		}
		if err := need(1); err != nil {
			return err
		}
		action := cliActions[cmd]
		if action == "merge" && *train {
			action = "merge_train"
		}
		if err := requireYes(action, *dry, *yes); err != nil { // before any network call
			return err
		}
		req := ActionRequest{Action: action, Ref: pos[0], Group: *group, User: *user, From: *from, To: *to, DryRun: *dry}
		if len(pos) > 1 {
			req.Topic = pos[1]
		}
		p, _, err := store.Do(req)
		if err != nil {
			return err
		}
		return printJSON(p)
	}
	fmt.Print(usage)
	return fmt.Errorf("unknown command %q", cmd)
}

// cliSnapshot is the data for view and copy: from the running serve when there is one (it polls
// first, so the data is current and GitLab gets one light request), else a full load of its own.
func cliSnapshot(store *Store) (*Snapshot, error) {
	info, ok := runningServe()
	if !ok {
		return store.Get(true)
	}
	res, err := http.Get(info.URL() + "/api/data?poll=1")
	if err != nil {
		return store.Get(true) // the lock says it runs, but it does not answer: read GitLab ourselves
	}
	defer res.Body.Close()
	var snap Snapshot
	if err := json.NewDecoder(res.Body).Decode(&snap); err != nil || res.StatusCode != http.StatusOK || snap.MRs == nil {
		return store.Get(true)
	}
	return &snap, nil
}

// cliActions maps a CLI command to the action name planFor knows.
var cliActions = map[string]string{
	"claim": "claim", "reviewer set": "set", "reviewer handover": "handover", "reviewer remove": "remove", "topic set": "topic",
	"merge": "merge", "automerge on": "automerge_on", "automerge off": "automerge_off",
	"retry": "retry", "rebase": "rebase", "ready": "ready", "draft": "draft",
}

// runBulk is the CLI side of POST /api/bulk: the same DoBulk, the BulkResult as JSON.
func runBulk(store *Store, cmd string, refs, pos []string, group string, dry bool) error {
	if cmd == "merge" {
		return errors.New("no bulk merge: a human chooses to merge per MR")
	}
	req := BulkRequest{Action: cliActions[cmd], Refs: refs, Group: group, DryRun: dry}
	if req.Action == "topic" { // topic set --mr a --mr b <name>
		if len(pos) < 1 {
			return fmt.Errorf("name is missing\n\n%s", usage)
		}
		req.Topic = pos[0]
	} else if len(pos) > 0 {
		return errors.New("give <ref> or --mr, not both")
	}
	res, err := store.DoBulk(req)
	if err != nil {
		return err
	}
	return printJSON(res)
}

// requireYes makes a real merge from the CLI an explicit human choice: look with --dry-run first.
func requireYes(action string, dry, yes bool) error {
	if (action == "merge" || action == "merge_train") && !dry && !yes {
		return errors.New("merging needs --yes. Look first with --dry-run to see what happens. AI agents never merge: let a human run this")
	}
	return nil
}

func viewJSON(snap *Snapshot, name string) any {
	pick := func(refs []string) []*MR {
		out := make([]*MR, 0, len(refs))
		for _, r := range refs {
			out = append(out, snap.MRs[r])
		}
		return out
	}
	switch name {
	case "mine":
		return pick(snap.Views.Mine)
	case "review":
		return pick(snap.Views.Review)
	case "claimable":
		return pick(snap.Views.Claimable)
	case "people":
		return snap.Views.People
	case "topics":
		return snap.Views.Topics
	}
	return snap
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func serve(store *Store, addr string, open bool) error {
	// One serve per user: a second one points to the first and stops.
	if !loopbackHost(addr) {
		// The page acts with your GitLab login; the Host check is no defence against a LAN client.
		return fmt.Errorf("addr %q: mrdash serve only listens on a loopback address (127.0.0.1, ::1 or localhost)", addr)
	}
	release, running, err := acquireServeLock(addr)
	if err != nil {
		return err
	}
	if running != nil {
		fmt.Printf("mrdash already running on %s (pid %d)\n", running.URL(), running.PID)
		if open {
			openBrowser(running.URL())
		}
		return nil
	}
	defer release()
	store.live = true
	go store.RunPoller(context.Background())
	if store.cfg.AutoUpdate {
		go runUpdater(context.Background(), release)
	}

	sub, _ := fs.Sub(dist, "web/dist")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(sub))
	// GET /api/data answers the current snapshot at once, with its sync status; no GitLab call.
	// ?poll=1 (Refresh button, mrdash view) first waits for a check that starts after the request:
	// every open MR compared with GitLab. ?refresh=1 (Full refresh) first waits for a full load.
	// A failed check or load still answers the data it has; sync says what failed.
	mux.HandleFunc("GET /api/data", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var err error
		switch {
		case q.Has("refresh"):
			err = store.Wait(r.Context(), laneFull, true)
		case q.Has("poll"):
			err = store.Wait(r.Context(), laneCheck, true)
		}
		if r.Context().Err() != nil {
			return
		}
		snap, gerr := store.Get(false)
		if gerr != nil {
			reply(w, nil, errors.Join(err, gerr))
			return
		}
		out := *snap
		st := store.Status()
		out.Sync = &st
		reply(w, &out, nil)
	})
	mux.HandleFunc("GET /api/events", serveEvents(store))
	mux.HandleFunc("GET /api/copy", func(w http.ResponseWriter, r *http.Request) {
		snap, err := store.Get(false)
		if err == nil {
			var text string
			if mr := r.URL.Query()["mr"]; len(mr) > 0 {
				text, err = mrsCopyText(snap, mr)
			} else {
				text, err = personCopyText(snap, r.URL.Query().Get("person"))
			}
			if err == nil {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				fmt.Fprint(w, text)
				return
			}
		}
		reply(w, nil, err)
	})
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) { reply(w, store.cfg, nil) })
	versions := &versionCache{}
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		reply(w, versions.info(r.Context(), store.cfg.AutoUpdate), nil)
	})
	mux.HandleFunc("GET /api/settings", handleGetSettings)
	mux.HandleFunc("PUT /api/settings", handlePutSettings)
	mux.HandleFunc("GET /api/audit", func(w http.ResponseWriter, r *http.Request) {
		entries, err := readAudit(200)
		reply(w, entries, err)
	})
	// One endpoint for all writes; the body names the action. Only called on an explicit click.
	mux.HandleFunc("POST /api/action", func(w http.ResponseWriter, r *http.Request) {
		var in ActionRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			reply(w, nil, err)
			return
		}
		t0 := time.Now()
		p, m, err := store.Do(in)
		if errors.Is(err, errChanged) {
			// The MR moved on: send the fresh plan, so the page can show it and ask again.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "plan": p, "mr": m})
			return
		}
		if err == nil && !in.DryRun && !p.Local {
			_, m, err = store.Fresh(in.Ref) // show the result of the write
		}
		if timingOn() {
			log.Printf("timing: action total=%s", time.Since(t0).Round(time.Millisecond))
		}
		reply(w, map[string]any{"plan": p, "mr": m}, err)
	})
	// Bulk: one action on a selection of MRs. The page does a dry run first, then sends the planned refs with their guards.
	mux.HandleFunc("POST /api/bulk", func(w http.ResponseWriter, r *http.Request) {
		var in BulkRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			replyBad(w, err)
			return
		}
		t0 := time.Now()
		res, err := store.DoBulk(in)
		if timingOn() {
			log.Printf("timing: bulk total=%s", time.Since(t0).Round(time.Millisecond))
		}
		if err != nil {
			replyBad(w, err)
			return
		}
		reply(w, res, nil)
	})
	url := "http://" + addr
	log.Printf("mrdash on %s", url)
	if open {
		go openBrowser(url)
	}
	// No WriteTimeout: /api/events is a long-lived stream. A slow client cannot hold a header open.
	srv := &http.Server{Addr: addr, Handler: localOnly(mux), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	return srv.ListenAndServe()
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

// replyBad answers a bad request: 400 and {error}.
func replyBad(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func openBrowser(url string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	exec.Command(name, url).Start()
}
