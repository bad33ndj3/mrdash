package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type User struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
}

type Reviewer struct {
	Username string `json:"username"`
	State    string `json:"state"` // UNREVIEWED, REVIEWED, REQUESTED_CHANGES, APPROVED, UNAPPROVED, REVIEW_STARTED
	Approved bool   `json:"approved"`
}

// Group is one approval rule. For code-owner rules it is a codeowner group.
type Group struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Required   int      `json:"required"`
	Approved   bool     `json:"approved"`
	ApprovedBy []string `json:"approvedBy"`
	Eligible   []string `json:"eligible"`
	// Assigned holds the MR's reviewers that are eligible for this group.
	Assigned []string `json:"assigned"`
	// Primary is set only when exactly one eligible reviewer is assigned.
	Primary     string `json:"primary,omitempty"`
	NeedsPickup bool   `json:"needsPickup"`
}

type Status struct {
	Key    string   `json:"key"`
	Label  string   `json:"label"`
	Detail string   `json:"detail,omitempty"`
	Actors []string `json:"actors"`           // who must act; a group name when no person is known
	Labels []string `json:"labels,omitempty"` // extra labels next to the status: auto-merge
	Under  *Status  `json:"under,omitempty"`  // draft only: the status it would have as a ready MR, shown beside "Draft"
	Rank   int      `json:"rank"`
	Sort   int      `json:"sort"` // position in actionOrder: what Mine and Review sort on
}

// Can says which MR actions are allowed right now, so the page only offers what works.
// canOf computes it; the Plan functions refuse when the matching flag is false.
type Can struct {
	Merge        bool `json:"merge"`
	MergeTrain   bool `json:"mergeTrain"`
	AutoMergeOn  bool `json:"autoMergeOn"`
	AutoMergeOff bool `json:"autoMergeOff"`
	Retry        bool `json:"retry"`
	Rebase       bool `json:"rebase"`
	Ready        bool `json:"ready"`
	Draft        bool `json:"draft"`
}

type Event struct {
	At      string   `json:"at"`
	Actor   string   `json:"actor"`
	Kind    string   `json:"kind"` // reviewer, approved, unapproved
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Auto    bool     `json:"auto,omitempty"` // within a minute of creation by the author: GitLab's auto-assign
}

type MR struct {
	Ref        string `json:"ref"`
	Project    string `json:"project"`
	ID         string `json:"id"`
	IID        string `json:"iid"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Author     string `json:"author"`
	Draft      bool   `json:"draft"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
	MergedAt   string `json:"mergedAt,omitempty"`
	Pipeline   string `json:"pipeline,omitempty"`
	PipelineID string `json:"pipelineId,omitempty"`
	HeadSha    string `json:"headSha"`
	Can        Can    `json:"can"`
	// AutoMergeStrategies are the strategies GitLab offers now (lowercase); PlanAutoMerge picks one.
	AutoMergeStrategies []string   `json:"autoMergeStrategies,omitempty"` // also in the disk cache: a dialog plans from it
	OpenThreads         int        `json:"openThreads"`
	Conflicts           bool       `json:"conflicts"`
	MergeStatus         string     `json:"mergeStatus,omitempty"`
	ApprovalsLeft       int        `json:"approvalsLeft"`
	TrainEnabled        bool       `json:"trainEnabled"`
	Reviewers           []Reviewer `json:"reviewers"`
	Groups              []Group    `json:"groups"`
	Status              Status     `json:"status"`
	FP                  string     `json:"fp,omitempty"`    // fingerprint for the incremental poll (fpOf)
	Topic               string     `json:"topic,omitempty"` // local, from topics.json (applyTopics)
	// The newest old-style topic comment, only read for the one-time import into topics.json.
	commentTopic, commentTopicAuthor string
	History                          []Event  `json:"history,omitempty"`
	Threads                          []Thread `json:"threads,omitempty"`
}

// Thread is one open (resolvable, unresolved) discussion.
type Thread struct {
	ID      string `json:"id"`
	Author  string `json:"author"`
	Preview string `json:"preview"`
	URL     string `json:"url"`
}

const previewMax = 140

var (
	mdPrefix = regexp.MustCompile(`^(?:#+\s*|>\s*|-\s+)+`)
	mdUnder  = regexp.MustCompile(`^(?:__)+|(?:__)+$`)
)

// isEmoji matches pictographs, dingbats and the joiners that glue emoji together.
func isEmoji(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF || r >= 0x2B00 && r <= 0x2BFF ||
		r >= 0x2300 && r <= 0x23FF || r == 0xFE0F || r == 0x200D || r == 0x20E3
}

// cleanLine strips emoji and markdown noise from one line: "**🔴 P1 · Test**" becomes "P1 · Test".
func cleanLine(line string) string {
	line = strings.Map(func(r rune) rune {
		if isEmoji(r) {
			return -1
		}
		return r
	}, line)
	line = strings.Join(strings.Fields(line), " ")
	line = mdPrefix.ReplaceAllString(line, "")
	line = strings.NewReplacer("**", "", "`", "").Replace(line)
	line = mdUnder.ReplaceAllString(strings.TrimSpace(line), "")
	return strings.Join(strings.Fields(line), " ")
}

// preview is the first line of body that has text left after cleaning, capped at previewMax characters.
func preview(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = cleanLine(line)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > previewMax {
			return strings.TrimSpace(string(r[:previewMax-1])) + "…"
		}
		return line
	}
	return ""
}

// extractThreads keeps the open discussions of d and remembers their authors in users.
// truncated is true when GitLab has more than the 100 discussions we asked for.
func extractThreads(d gqlDiscussions, users map[string]User) (threads []Thread, truncated bool) {
	for _, n := range d.Nodes {
		if !n.Resolvable || n.Resolved || len(n.Notes.Nodes) == 0 {
			continue
		}
		note := n.Notes.Nodes[0]
		rememberUser(users, note.Author)
		threads = append(threads, Thread{ID: n.ID, Author: note.Author.Username, Preview: preview(note.Body), URL: note.URL})
	}
	return threads, d.PageInfo.HasNextPage
}

func rememberUser(users map[string]User, u gqlUser) {
	if u.Username == "" {
		return
	}
	if old, ok := users[u.Username]; !ok || old.Name == "" {
		users[u.Username] = User{u.Username, u.Name, absAvatar(u.AvatarURL)}
	}
}

// The proposed order from SPEC.md: the first status that applies wins.
// Draft sits right after merged; auto-merge is no status but an extra label (Status.Labels).
var statusOrder = []string{"merged", "draft", "train", "ready", "pipeline_failed", "conflict", "approval", "threads", "running", "unknown"}

func rank(key string) int { return slices.Index(statusOrder, key) }

const topicMarker = "<!-- mrdash:onderwerp -->"

var (
	topicLine = regexp.MustCompile(`(?mi)^(?:Topic|Onderwerp):\s*(.*)$`)
	mention   = regexp.MustCompile(`@([\w.\-]+)`)
	reviewOps = regexp.MustCompile(`(requested review from|removed review request for)`)
)

// isNoTopic is true for the words that mean "no topic": "none", and "geen" from older comments.
func isNoTopic(s string) bool {
	s = strings.TrimSpace(s)
	return strings.EqualFold(s, "none") || strings.EqualFold(s, "geen")
}

// absAvatar makes GitLab's relative upload paths loadable from the local page.
func absAvatar(u string) string {
	if strings.HasPrefix(u, "/") {
		return "https://" + gitlabHost + u
	}
	return u
}

func shortName(project string) string { return project[strings.LastIndex(project, "/")+1:] }

func isBot(username string) bool {
	return strings.HasPrefix(username, "service_account") || strings.HasSuffix(username, "-bot") || strings.HasPrefix(username, "project_")
}

func buildMR(project string, trainEnabled bool, g gqlMR, users map[string]User) MR {
	remember := func(u gqlUser) { rememberUser(users, u) }
	remember(g.Author)
	m := MR{
		Ref: shortName(project) + "!" + g.IID, Project: project, ID: g.ID, IID: g.IID, Title: g.Title, URL: g.WebURL,
		Author: g.Author.Username, Draft: g.Draft, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
		OpenThreads: g.ResolvableDiscussions - g.ResolvedDiscussions, Conflicts: g.Conflicts,
		MergeStatus: g.DetailedMergeStatus, TrainEnabled: trainEnabled, Reviewers: []Reviewer{}, Groups: []Group{},
	}
	if g.MergedAt != nil {
		m.MergedAt = *g.MergedAt
	}
	if g.HeadPipeline != nil {
		m.Pipeline, m.PipelineID = g.HeadPipeline.Status, g.HeadPipeline.ID
	}
	m.HeadSha, m.AutoMergeStrategies = g.DiffHeadSha, g.AvailableAutoMergeStrategies
	if g.ApprovalsLeft != nil {
		m.ApprovalsLeft = *g.ApprovalsLeft
	}
	var reviewerNames []string
	for _, r := range g.Reviewers.Nodes {
		remember(r.gqlUser)
		m.Reviewers = append(m.Reviewers, Reviewer{r.Username, r.Interaction.ReviewState, r.Interaction.Approved})
		reviewerNames = append(reviewerNames, r.Username)
	}
	for _, r := range g.ApprovalState.Rules {
		if r.ApprovalsRequired == 0 {
			continue
		}
		grp := Group{Name: r.Name, Type: r.Type, Required: r.ApprovalsRequired, Approved: r.Approved, ApprovedBy: []string{}, Eligible: []string{}, Assigned: []string{}}
		for _, u := range r.ApprovedBy.Nodes {
			grp.ApprovedBy = append(grp.ApprovedBy, u.Username)
		}
		for _, u := range r.EligibleApprovers {
			if u.Username == m.Author {
				continue
			}
			grp.Eligible = append(grp.Eligible, u.Username)
			if slices.Contains(reviewerNames, u.Username) {
				grp.Assigned = append(grp.Assigned, u.Username)
			}
		}
		if len(grp.Assigned) == 1 {
			grp.Primary = grp.Assigned[0]
		}
		grp.NeedsPickup = r.Type == "CODE_OWNER" && !r.Approved && len(grp.Assigned) != 1
		m.Groups = append(m.Groups, grp)
	}
	// Projects without code owners: one "Anyone" group that needs any reviewer at all.
	if !slices.ContainsFunc(m.Groups, func(x Group) bool { return x.Type == "CODE_OWNER" }) && g.MergedAt == nil {
		grp := Group{Name: "Anyone", Type: "ANYONE", Required: 1, Approved: g.Approved, ApprovedBy: []string{}, Eligible: []string{}, Assigned: reviewerNames}
		if grp.Assigned == nil {
			grp.Assigned = []string{}
		}
		if len(reviewerNames) > 0 {
			grp.Primary = reviewerNames[0]
		}
		grp.NeedsPickup = !g.Approved && len(reviewerNames) == 0
		m.Groups = append(m.Groups, grp)
	}
	m.Status = statusOf(g, m)
	m.Status.Rank, m.Status.Sort = rank(m.Status.Key), sortOf(m.Status.Key)
	m.Can = canOf(g, m)
	m.FP = fpOf(g)
	return m
}

// canOf decides which actions are allowed on an open MR; m must already have its Status.
// Merged and closed MRs allow nothing. Ready and draft are checked here on permission only:
// the Plan also demands that I am the author.
func canOf(g gqlMR, m MR) Can {
	if g.State != "opened" || m.MergedAt != "" {
		return Can{}
	}
	perm := g.UserPermissions
	has := func(s string) bool { return slices.Contains(g.AvailableAutoMergeStrategies, s) }
	ready, inTrain := m.Status.Key == "ready", m.Status.Key == "train"
	return Can{
		// Merge trains refuse a direct merge, so only train-less projects get a plain Merge.
		Merge:      ready && !has("merge_train") && !m.TrainEnabled && perm.CanMerge && !g.AutoMergeEnabled,
		MergeTrain: ready && has("merge_train") && perm.CanMerge,
		AutoMergeOn: !m.Draft && !ready && !inTrain && !g.AutoMergeEnabled && perm.CanMerge &&
			(has("merge_when_checks_pass") || has("add_to_merge_train_when_checks_pass")),
		AutoMergeOff: g.AutoMergeEnabled && g.MergeTrainCar == nil && g.MergeTrainIndex == nil && perm.CanMerge,
		Retry:        m.Pipeline == "FAILED" && m.PipelineID != "" && perm.PushToSourceBranch,
		Rebase:       g.DivergedFromTargetBranch && !m.Conflicts && !g.RebaseInProgress && perm.PushToSourceBranch,
		Ready:        m.Draft && perm.UpdateMergeRequest,
		Draft:        !m.Draft && !inTrain && perm.UpdateMergeRequest,
	}
}

func statusOf(g gqlMR, m MR) Status {
	st := baseStatus(g, m)
	if m.Draft && st.Key == "draft" {
		// A draft still shows what it waits for: red pipeline, conflict, approval.
		ready := m
		ready.Draft = false
		if u := baseStatus(g, ready); u.Key != "unknown" && u.Key != "train" && u.Key != "merged" {
			st.Under = &Status{Key: u.Key, Label: u.Label, Detail: u.Detail, Actors: u.Actors}
		}
	}
	if g.AutoMergeEnabled && st.Key != "merged" && st.Key != "train" {
		st.Labels = append(st.Labels, autoMergeLabel(g))
	}
	return st
}

func autoMergeLabel(g gqlMR) string {
	detail := map[string]string{ // #nosec G101 -- labels, not credentials
		"merge_when_checks_pass":              "merges when checks pass",
		"add_to_merge_train_when_checks_pass": "joins the merge train when checks pass",
		"merge_train":                         "in the train",
	}
	if g.AutoMergeStrategy != nil && detail[*g.AutoMergeStrategy] != "" {
		return "Auto-merge on: " + detail[*g.AutoMergeStrategy]
	}
	return "Auto-merge on"
}

func baseStatus(g gqlMR, m MR) Status {
	author := []string{m.Author}
	switch {
	case m.MergedAt != "":
		return Status{Key: "merged", Label: "Merged", Actors: []string{}}
	case m.Draft:
		return Status{Key: "draft", Label: "Draft", Actors: author}
	case g.MergeTrainCar != nil || g.MergeTrainIndex != nil:
		pos := ""
		if g.MergeTrainIndex != nil {
			pos = "position " + strconv.Itoa(*g.MergeTrainIndex+1)
		}
		return Status{Key: "train", Label: "In merge train", Detail: pos, Actors: []string{}}
	case g.Approved && m.Pipeline == "SUCCESS" && m.OpenThreads == 0 && !m.Conflicts:
		return Status{Key: "ready", Label: "Ready to merge", Actors: author}
	case m.Pipeline == "FAILED":
		return Status{Key: "pipeline_failed", Label: "Pipeline failed", Actors: author}
	case m.Conflicts:
		return Status{Key: "conflict", Label: "Conflict", Actors: author}
	case !g.Approved:
		return approvalStatus(m)
	case m.OpenThreads > 0:
		return Status{Key: "threads", Label: "Open threads", Detail: plural(m.OpenThreads, "open thread", "open threads"), Actors: author}
	case m.Pipeline == "RUNNING" || m.Pipeline == "PENDING" || m.Pipeline == "CREATED" || m.Pipeline == "WAITING_FOR_RESOURCE" || m.Pipeline == "PREPARING":
		return Status{Key: "running", Label: "Pipeline running", Actors: []string{}}
	}
	return Status{Key: "unknown", Label: "Unknown", Detail: strings.ToLower(m.MergeStatus), Actors: []string{}}
}

// approvalStatus names the groups still missing an approval. Code-owner groups come first,
// because QA/Production usually fill up with the same approval.
func approvalStatus(m MR) Status {
	var open []Group
	for _, g := range m.Groups {
		if !g.Approved && g.Type != "ANYONE" {
			open = append(open, g)
		}
	}
	if co := slices.DeleteFunc(slices.Clone(open), func(g Group) bool { return g.Type != "CODE_OWNER" }); len(co) > 0 {
		open = co
	}
	var names, actors []string
	for _, g := range open {
		names = append(names, g.Name)
		if len(g.Assigned) > 0 {
			actors = append(actors, g.Assigned...)
		} else {
			actors = append(actors, g.Name)
		}
	}
	if len(open) == 0 {
		actors = []string{}
		for _, r := range m.Reviewers {
			actors = append(actors, r.Username)
		}
		if len(actors) == 0 {
			actors = []string{"Anyone"}
		}
	}
	slices.Sort(actors)
	return Status{Key: "approval", Label: "Waiting for approval", Detail: strings.Join(names, ", "), Actors: slices.Compact(actors)}
}

// applyNotes fills reviewer history, and the old topic comment for the one-time import.
func applyNotes(m *MR, notes []gqlNote) {
	created, _ := time.Parse(time.RFC3339, m.CreatedAt)
	var topicAt string
	for _, n := range notes {
		if !n.System && strings.Contains(n.Body, topicMarker) && n.CreatedAt >= topicAt {
			topicAt = n.CreatedAt
			m.commentTopicAuthor, m.commentTopic = n.Author.Username, ""
			if t := topicLine.FindStringSubmatch(n.Body); t != nil && !isNoTopic(t[1]) {
				m.commentTopic = strings.TrimSpace(t[1])
			}
		}
		if n.Meta == nil {
			continue
		}
		switch n.Meta.Action {
		case "reviewer":
			e := Event{At: n.CreatedAt, Actor: n.Author.Username, Kind: "reviewer"}
			added, removed := parseReviewerNote(n.Body)
			e.Added, e.Removed = added, removed
			at, _ := time.Parse(time.RFC3339, n.CreatedAt)
			e.Auto = n.Author.Username == m.Author && len(removed) == 0 && at.Sub(created) < time.Minute
			m.History = append(m.History, e)
		case "approved", "unapproved":
			m.History = append(m.History, Event{At: n.CreatedAt, Actor: n.Author.Username, Kind: n.Meta.Action})
		}
	}
	slices.SortFunc(m.History, func(a, b Event) int { return strings.Compare(a.At, b.At) })
}

// parseReviewerNote reads bodies like
// "requested review from @a, @b, and @c" and "removed review request for @x".
func parseReviewerNote(body string) (added, removed []string) {
	locs := reviewOps.FindAllStringIndex(body, -1)
	for i, loc := range locs {
		end := len(body)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		names := []string{}
		for _, mm := range mention.FindAllStringSubmatch(body[loc[1]:end], -1) {
			names = append(names, mm[1])
		}
		if strings.HasPrefix(body[loc[0]:loc[1]], "requested") {
			added = append(added, names...)
		} else {
			removed = append(removed, names...)
		}
	}
	return added, removed
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
