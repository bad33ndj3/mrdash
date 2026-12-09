package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// Every write goes through a Plan, so --dry-run shows exactly what would be sent.
// A GraphQL plan has Mutation and Variables; a REST plan has Method and Path instead.
type Plan struct {
	Ref       string         `json:"ref"`
	Summary   string         `json:"summary"`
	Mutation  string         `json:"mutation"`
	Variables map[string]any `json:"variables"`
	Method    string         `json:"method,omitempty"`
	Path      string         `json:"path,omitempty"` // REST: no /api/v4/ prefix, project URL-encoded
	// Notice is an English one-liner for the dialog: who GitLab mails because of this write.
	Notice string `json:"notice,omitempty"`
	// Guard is what the user saw: a digest of exactly what the plan would send (see planFor). The
	// page sends it back with Apply; a different value means the MR moved on.
	Guard  string `json:"guard,omitempty"`
	DryRun bool   `json:"dryRun"`
	// Local: the write only changes a file on this computer (topics.json), never GitLab, and is not audited.
	Local    bool   `json:"local,omitempty"`
	localKey string // topics.json key
	// Audit data: what the audit log records after a real write.
	Action string `json:"-"` // claim, set, handover, remove, topic, merge, merge_train, automerge_on, automerge_off, retry, rebase, ready
	Before any    `json:"-"` // reviewer usernames, the topic string, or a short state
	After  any    `json:"-"`
	Result any    `json:"result,omitempty"`
}

// Run is the only place that sends a write.
func (p *Plan) Run() error {
	if p.DryRun {
		return nil
	}
	if p.Local {
		return setTopic(p.localKey, fmt.Sprint(p.After))
	}
	if p.Path != "" {
		if _, err := rest(interactive(context.Background()), p.Method, p.Path); err != nil {
			return err
		}
		p.Result = map[string]any{"ok": true}
		return nil
	}
	var out map[string]any
	if err := gql(interactive(context.Background()), p.Mutation, p.Variables, &out); err != nil {
		return err
	}
	for _, v := range out {
		if m, ok := v.(map[string]any); ok {
			if errs, _ := m["errors"].([]any); len(errs) > 0 {
				return fmt.Errorf("gitlab: %v", errs)
			}
		}
	}
	p.Result = out
	return nil
}

// resolve finds an MR by ref ("api!42" or "acme/api!42") in a fresh snapshot.
func resolve(snap *Snapshot, ref string) (*MR, error) {
	if m := snap.MRs[ref]; m != nil {
		return m, nil
	}
	if path, iid, ok := strings.Cut(ref, "!"); ok {
		if m := snap.MRs[shortName(path)+"!"+iid]; m != nil && m.Project == path {
			return m, nil
		}
	}
	return nil, fmt.Errorf("MR %q not found in %v", ref, snap.Projects)
}

func reviewerNames(m *MR) []string {
	out := []string{}
	for _, r := range m.Reviewers {
		out = append(out, r.Username)
	}
	return out
}

const reviewerNotice = "When the reviewer list changes, GitLab mails both new and removed reviewers."

func setReviewersPlan(m *MR, users []string, summary string) *Plan {
	return &Plan{Ref: m.Ref, Summary: summary, Mutation: setReviewersMutation, Notice: reviewerNotice,
		Variables: map[string]any{"p": m.Project, "iid": m.IID, "users": users},
		Action:    "set", Before: reviewerNames(m), After: users}
}

// PlanGroupReviewer makes user the one primary reviewer of group: the group's other
// eligible reviewers are removed, reviewers from other groups stay.
func PlanGroupReviewer(m *MR, group, user string) (*Plan, error) {
	i := slices.IndexFunc(m.Groups, func(g Group) bool { return g.Name == group })
	if i < 0 {
		return nil, fmt.Errorf("%s has no group %q", m.Ref, group)
	}
	g := m.Groups[i]
	if g.Type != "CODE_OWNER" && g.Type != "ANYONE" {
		return nil, fmt.Errorf("%q is not a codeowner group; pick a codeowner group", group)
	}
	if g.Type != "ANYONE" && !slices.Contains(g.Eligible, user) {
		return nil, fmt.Errorf("%s may not approve group %q (allowed: %s)", user, group, strings.Join(g.Eligible, ", "))
	}
	// Remove the group's other reviewers, unless they also cover another open codeowner group.
	coversOther := func(u string) bool {
		return slices.ContainsFunc(m.Groups, func(o Group) bool {
			return o.Name != g.Name && o.Type == "CODE_OWNER" && !o.Approved && slices.Contains(o.Assigned, u)
		})
	}
	users := slices.DeleteFunc(reviewerNames(m), func(u string) bool {
		return g.Type != "ANYONE" && u != user && slices.Contains(g.Assigned, u) && !coversOther(u)
	})
	if !slices.Contains(users, user) {
		users = append(users, user)
	}
	return setReviewersPlan(m, users, fmt.Sprintf("%s becomes primary reviewer for %s", user, group)), nil
}

// PlanGroupReviewers is PlanGroupReviewer for several groups at once, as one write.
func PlanGroupReviewers(m *MR, picks map[string]string) (*Plan, error) {
	if len(picks) == 0 {
		return nil, errors.New("no reviewers chosen")
	}
	mc := *m
	var last *Plan
	var parts []string
	for _, g := range slices.Sorted(maps.Keys(picks)) {
		p, err := PlanGroupReviewer(&mc, g, picks[g])
		if err != nil {
			return nil, err
		}
		mc.Reviewers = nil
		for _, u := range p.After.([]string) {
			mc.Reviewers = append(mc.Reviewers, Reviewer{Username: u})
		}
		parts = append(parts, fmt.Sprintf("%s for %s", picks[g], g))
		last = p
	}
	p := setReviewersPlan(m, last.After.([]string), fmt.Sprintf("primary reviewers of %s: %s", m.Ref, strings.Join(parts, ", ")))
	p.Action = "set"
	return p, nil
}

// PlanClaim makes me primary reviewer (claim). Without a group it picks the first group that
// needs a reviewer and that I may approve.
func PlanClaim(m *MR, me, group string) (*Plan, error) {
	if m.Author == me {
		return nil, errors.New("you cannot claim your own MR")
	}
	if group == "" {
		for _, g := range m.Groups {
			if g.NeedsPickup && (g.Type == "ANYONE" || slices.Contains(g.Eligible, me)) {
				group = g.Name
				break
			}
		}
	}
	if group == "" {
		return nil, fmt.Errorf("%s has no group you can claim; pass --group", m.Ref)
	}
	p, err := PlanGroupReviewer(m, group, me)
	if p != nil {
		p.Action = "claim"
	}
	return p, err
}

// PlanHandover swaps reviewer from for to (hand over).
func PlanHandover(m *MR, from, to string) (*Plan, error) {
	users := reviewerNames(m)
	i := slices.Index(users, from)
	if i < 0 {
		return nil, fmt.Errorf("%s is not a reviewer of %s", from, m.Ref)
	}
	if to == m.Author {
		return nil, errors.New("the author cannot be a reviewer")
	}
	users = slices.Delete(users, i, i+1)
	if !slices.Contains(users, to) {
		users = append(users, to)
	}
	p := setReviewersPlan(m, users, fmt.Sprintf("review of %s goes from %s to %s", m.Ref, from, to))
	p.Action = "handover"
	return p, nil
}

// PlanRemoveReviewer takes user off the reviewer list; nobody takes over.
func PlanRemoveReviewer(m *MR, user string) (*Plan, error) {
	users := reviewerNames(m)
	i := slices.Index(users, user)
	if i < 0 {
		return nil, fmt.Errorf("%s is not a reviewer of %s", user, m.Ref)
	}
	p := setReviewersPlan(m, slices.Delete(users, i, i+1), fmt.Sprintf("%s is removed as reviewer of %s", user, m.Ref))
	p.Action = "remove"
	return p, nil
}

// PlanTopic sets the topic in topics.json on this computer; nothing goes to GitLab.
func PlanTopic(m *MR, topic string) *Plan {
	topic = strings.TrimSpace(topic)
	summary := fmt.Sprintf("topic of %s becomes %q", m.Ref, topic)
	if topic == "" {
		summary = fmt.Sprintf("topic of %s is removed", m.Ref)
	}
	return &Plan{Ref: m.Ref, Summary: summary, Local: true, localKey: topicKey(m),
		Notice: "Only on this computer (topics.json): nothing goes to GitLab, nobody gets a mail.",
		Action: "topic", Before: m.Topic, After: topic}
}

// refuse is the error for an action that the MR's Can flags do not allow.
func refuse(m *MR, what string) error {
	return fmt.Errorf("%s: cannot %s now (status: %s)", m.Ref, what, strings.ToLower(m.Status.Label))
}

// mergeVars are the variables of mergeRequestAccept; no strategy means merge now.
func mergeVars(m *MR, strategy string) map[string]any {
	v := map[string]any{"p": m.Project, "iid": m.IID, "sha": m.HeadSha}
	if strategy != "" {
		v["strategy"] = strategy
	}
	return v
}

// PlanMerge merges now (projects without a merge train).
func PlanMerge(m *MR) (*Plan, error) {
	if !m.Can.Merge {
		return nil, refuse(m, "merge")
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("%s will be merged", m.Ref), Mutation: mergeAcceptMutation,
		Variables: mergeVars(m, ""), Action: "merge", Before: m.Status.Label, After: "merged",
		Notice: "GitLab mails followers and participants that the MR is merged, based on their settings. You cannot undo a merge."}, nil
}

// PlanMergeTrain puts the MR in the merge train.
func PlanMergeTrain(m *MR) (*Plan, error) {
	if !m.Can.MergeTrain {
		return nil, refuse(m, "join the merge train")
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("%s joins the merge train", m.Ref), Mutation: mergeAcceptMutation,
		Variables: mergeVars(m, "MERGE_TRAIN"), Action: "merge_train", Before: m.Status.Label, After: "in merge train",
		Notice: "GitLab puts the MR in the merge train and mails followers and participants (\"set to auto-merge\"), based on their settings."}, nil
}

// PlanAutoMerge switches auto-merge on (merge, or join the train, once the checks pass) or off.
func PlanAutoMerge(m *MR, on bool) (*Plan, error) {
	if !on {
		if !m.Can.AutoMergeOff {
			return nil, refuse(m, "turn auto-merge off")
		}
		return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("auto-merge of %s goes off", m.Ref), Mutation: "REST POST cancel_auto_merge",
			Variables: map[string]any{}, Method: "POST", Path: restMR(m, "cancel_auto_merge"),
			Action: "automerge_off", Before: "auto-merge on", After: "auto-merge off",
			Notice: "Turning auto-merge off is not in GitLab's notification list: no mail."}, nil
	}
	if !m.Can.AutoMergeOn {
		return nil, refuse(m, "turn auto-merge on")
	}
	strategy, what := "MERGE_WHEN_CHECKS_PASS", "merges when the checks pass"
	if slices.Contains(m.AutoMergeStrategies, "add_to_merge_train_when_checks_pass") {
		strategy, what = "ADD_TO_MERGE_TRAIN_WHEN_CHECKS_PASS", "joins the merge train when the checks pass"
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("auto-merge on: %s %s", m.Ref, what), Mutation: mergeAcceptMutation,
		Variables: mergeVars(m, strategy), Action: "automerge_on", Before: "auto-merge off", After: "auto-merge on (" + strings.ToLower(strategy) + ")",
		Notice: "GitLab mails followers and participants that auto-merge is on (also when the MR joins the train), based on their settings."}, nil
}

// PlanRetry restarts the failed jobs of the MR's head pipeline.
func PlanRetry(m *MR) (*Plan, error) {
	if !m.Can.Retry {
		return nil, refuse(m, "restart the pipeline")
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("restart the failed jobs of the pipeline of %s", m.Ref), Mutation: pipelineRetryMutation,
		Variables: map[string]any{"id": m.PipelineID}, Action: "retry", Before: "pipeline " + m.Pipeline, After: "pipeline restarted",
		Notice: "Restarting a pipeline mails nobody on the MR; pipeline mails only go to whoever started the pipeline."}, nil
}

// PlanRebase rebases the source branch on the target branch.
func PlanRebase(m *MR) (*Plan, error) {
	if !m.Can.Rebase {
		return nil, refuse(m, "rebase")
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("rebase %s on the target branch", m.Ref), Mutation: "REST PUT rebase", Variables: map[string]any{},
		Method: "PUT", Path: restMR(m, "rebase"), Action: "rebase", Before: "behind the target branch", After: "rebase started",
		Notice: "Rebase is not in GitLab's notification list: no mail. The branch gets a new commit and so a new pipeline; if \"remove approvals on new commits\" is on, the approvals are removed."}, nil
}

// PlanReady takes a draft out of draft. Only the author does that.
func PlanReady(m *MR, me string) (*Plan, error) {
	if m.Author != me {
		return nil, errors.New("only the author marks an MR as ready")
	}
	if !m.Can.Ready {
		return nil, refuse(m, "mark as ready")
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("%s goes from draft to ready", m.Ref), Mutation: setDraftMutation,
		Variables: map[string]any{"p": m.Project, "iid": m.IID, "draft": false}, Action: "ready", Before: "draft", After: "ready",
		Notice: "GitLab mails followers and participants that the MR is ready (\"marked as ready\"), based on their settings."}, nil
}

// PlanDraft puts an open MR back on draft: the counterpart of PlanReady. Only the author does that.
func PlanDraft(m *MR, me string) (*Plan, error) {
	if m.Author != me {
		return nil, errors.New("only the author marks an MR as draft")
	}
	if !m.Can.Draft {
		return nil, refuse(m, "mark as draft")
	}
	return &Plan{Ref: m.Ref, Summary: fmt.Sprintf("%s goes back to draft", m.Ref), Mutation: setDraftMutation,
		Variables: map[string]any{"p": m.Project, "iid": m.IID, "draft": true}, Action: "draft", Before: "ready", After: "draft",
		Notice: "GitLab adds the system note \"marked this merge request as draft\". GitLab's notification list has no event for it, so normally nobody gets a mail."}, nil
}

// restMR is the REST path of an MR sub-resource; the project path must be URL-encoded.
func restMR(m *MR, tail string) string {
	return "projects/" + url.PathEscape(m.Project) + "/merge_requests/" + m.IID + "/" + tail
}

// ActionRequest is one write, from the CLI or from POST /api/action.
type ActionRequest struct {
	Action, Ref, Group, User, From, To, Topic string
	// Picks is group -> user for set_all: one plan for several groups.
	Picks map[string]string
	// Guard is plan.guard from the dry-run the user looked at; empty skips the check.
	Guard  string
	DryRun bool
}

// errChanged: the plan made from the fresh MR differs from the dry run the user confirmed.
// The page then shows the new plan and asks again.
//nolint:staticcheck // ST1005: the UI shows this as a sentence
var errChanged = errors.New("The MR changed since you looked. Check the new plan and apply again.")

// planFor picks the Plan for an action name; the CLI and POST /api/action both use it. Every GitLab
// plan gets a guard: a digest of exactly what it would send. The variables hold the head sha (merge,
// auto-merge), the pipeline (retry) and the reviewer list, so any of those changing changes the guard.
func planFor(action string, m *MR, me string, a ActionRequest) (*Plan, error) {
	p, err := planOf(action, m, me, a)
	if p != nil && !p.Local {
		p.Guard = planDigest(p)
	}
	return p, err
}

// planDigest names exactly what a plan would send; reviewer order does not count.
func planDigest(p *Plan) string {
	v := maps.Clone(p.Variables)
	if users, ok := v["users"].([]string); ok {
		v["users"] = slices.Sorted(slices.Values(users))
	}
	b, _ := json.Marshal([]any{p.Mutation, v, p.Method, p.Path})
	sum := sha256.Sum256(b)
	return "w:" + hex.EncodeToString(sum[:6])
}

func planOf(action string, m *MR, me string, a ActionRequest) (*Plan, error) {
	switch action {
	case "claim":
		return PlanClaim(m, me, a.Group)
	case "set":
		return PlanGroupReviewer(m, a.Group, a.User)
	case "handover":
		return PlanHandover(m, a.From, a.To)
	case "set_all":
		return PlanGroupReviewers(m, a.Picks)
	case "remove":
		return PlanRemoveReviewer(m, a.User)
	case "topic":
		return PlanTopic(m, a.Topic), nil
	case "merge":
		return PlanMerge(m)
	case "merge_train":
		return PlanMergeTrain(m)
	case "automerge_on":
		return PlanAutoMerge(m, true)
	case "automerge_off":
		return PlanAutoMerge(m, false)
	case "retry":
		return PlanRetry(m)
	case "rebase":
		return PlanRebase(m)
	case "ready":
		return PlanReady(m, me)
	case "draft":
		return PlanDraft(m, me)
	}
	return nil, fmt.Errorf("unknown action %q", action)
}

// Do reads the MR fresh, plans, checks the guard, runs and audits. It returns the plan and the MR
// as read before the write; callers that show the result re-read it themselves.
func (s *Store) Do(req ActionRequest) (*Plan, *MR, error) {
	if req.Action == "topic" {
		return s.doTopic(req)
	}
	snap, m, err := s.current(req.Ref, req.DryRun)
	if err != nil {
		return nil, nil, err
	}
	p, err := planFor(req.Action, m, snap.Me, req)
	if err != nil {
		return nil, m, err
	}
	return s.finish(snap, m, p, req)
}

// current is the MR a plan is made from. A dry run in serve reads the snapshot, which live refresh
// keeps current: the dialog fills at once, without GitLab. A real write (and the CLI) reads GitLab
// first; the guard then refuses when that differs from the dry run the user confirmed.
func (s *Store) current(ref string, dry bool) (*Snapshot, *MR, error) {
	if !dry {
		return s.fresh(ref, false) // the plan needs no threads; one request instead of two
	}
	if !s.live {
		return s.Fresh(ref)
	}
	snap, err := s.Get(false)
	if err != nil {
		return nil, nil, err
	}
	m, err := resolve(snap, ref)
	if err != nil {
		return nil, nil, err
	}
	return snap, m, nil
}

// finish checks the guard, runs and audits a plan that was made from the fresh MR m.
func (s *Store) finish(snap *Snapshot, m *MR, p *Plan, req ActionRequest) (*Plan, *MR, error) {
	if req.Guard != "" && req.Guard != p.Guard {
		return p, m, errChanged
	}
	p.DryRun = req.DryRun
	if err := p.Run(); err != nil {
		return p, m, err
	}
	if p.Local || p.DryRun {
		return p, m, nil
	}
	if err := writeAudit(snap.Me, p); err != nil {
		log.Printf("writing audit log failed: %v", err)
	}
	return p, m, nil
}

// doTopic is the local topic write: no GitLab read, no guard, no audit. It returns the MR with
// its new topic, and puts that copy in the current snapshot.
func (s *Store) doTopic(req ActionRequest) (*Plan, *MR, error) {
	snap, err := s.Get(false)
	if err != nil {
		return nil, nil, err
	}
	m, err := resolve(snap, req.Ref)
	if err != nil {
		return nil, nil, err
	}
	p := PlanTopic(m, req.Topic)
	p.DryRun = req.DryRun
	if err := p.Run(); err != nil || p.DryRun {
		return p, m, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snap
	next := *cur
	next.MRs = maps.Clone(cur.MRs)
	if old := next.MRs[m.Ref]; old != nil {
		c := *old
		c.Topic = fmt.Sprint(p.After)
		next.MRs[m.Ref] = &c
		m = &c
	}
	next.Views = buildViews(&next)
	s.snap = &next
	s.notifyLocked([]string{m.Ref}, true)
	return p, m, nil
}

// Bulk: one action on a selection of MRs. Merging is never bulk: a merge is a conscious choice per MR.
const maxBulkRefs = 50

var bulkActions = map[string]bool{"claim": true, "topic": true, "automerge_on": true, "automerge_off": true, "retry": true, "draft": true}

const errBulkAction = "this action cannot run in bulk"

// BulkRequest is POST /api/bulk. Guards maps a ref to the plan.guard of its dry run.
type BulkRequest struct {
	Action string            `json:"action"`
	Refs   []string          `json:"refs"`
	Topic  string            `json:"topic"`
	Group  string            `json:"group"`
	Guards map[string]string `json:"guards"`
	DryRun bool              `json:"dryRun"`
}

type BulkSkip struct {
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

type BulkFailed struct {
	Ref   string `json:"ref"`
	Error string `json:"error"`
}

// BulkResult: Plans has one plan per MR that can do the action (dry run) or that was attempted
// (real run, also the ones that failed). Skipped cannot do it now; Failed were refused on a real run.
type BulkResult struct {
	Plans   []*Plan      `json:"plans"`
	Skipped []BulkSkip   `json:"skipped"`
	Failed  []BulkFailed `json:"failed"`
}

// bulkCheck rejects a bad request before anything is read or written.
func bulkCheck(req BulkRequest) error {
	if !bulkActions[req.Action] {
		return errors.New(errBulkAction)
	}
	if len(req.Refs) == 0 {
		return errors.New("no MRs selected")
	}
	if len(req.Refs) > maxBulkRefs {
		return fmt.Errorf("too many MRs: %d, at most %d at a time", len(req.Refs), maxBulkRefs)
	}
	return nil
}

// bulkPlan is the per-MR decision: the plan for this MR, or why it cannot do the action now.
func bulkPlan(action string, m *MR, me string, req BulkRequest) (*Plan, error) {
	if !bulkActions[action] {
		return nil, errors.New(errBulkAction)
	}
	return planFor(action, m, me, ActionRequest{Action: action, Ref: m.Ref, Group: req.Group, Topic: req.Topic})
}

// DoBulk runs the action per MR, one after the other. One MR that cannot or fails never stops the batch.
// Every real write is audited per MR by finish.
func (s *Store) DoBulk(req BulkRequest) (BulkResult, error) {
	res := BulkResult{Plans: []*Plan{}, Skipped: []BulkSkip{}, Failed: []BulkFailed{}}
	if err := bulkCheck(req); err != nil {
		return res, err
	}
	skip := func(ref string, err error) {
		reason := strings.TrimPrefix(err.Error(), ref+": ")
		res.Skipped = append(res.Skipped, BulkSkip{Ref: ref, Reason: reason})
	}
	seen := map[string]bool{}
	for _, ref := range req.Refs {
		if req.Action == "topic" { // local: no GitLab read or write
			p, m, err := s.doTopic(ActionRequest{Action: "topic", Ref: ref, Topic: req.Topic, DryRun: req.DryRun})
			switch {
			case m == nil:
				skip(ref, err)
			case seen[m.Ref]:
				skip(ref, errors.New("listed twice"))
			case err != nil:
				res.Plans = append(res.Plans, p)
				res.Failed = append(res.Failed, BulkFailed{Ref: ref, Error: err.Error()})
			default:
				res.Plans = append(res.Plans, p)
			}
			if m != nil {
				seen[m.Ref] = true
			}
			continue
		}
		snap, m, err := s.current(ref, req.DryRun)
		if err != nil {
			skip(ref, err)
			continue
		}
		if seen[m.Ref] {
			skip(ref, errors.New("listed twice"))
			continue
		}
		seen[m.Ref] = true
		p, err := bulkPlan(req.Action, m, snap.Me, req)
		if err != nil {
			skip(ref, errors.New(strings.TrimPrefix(err.Error(), m.Ref+": ")))
			continue
		}
		p, _, err = s.finish(snap, m, p, ActionRequest{Guard: req.Guards[ref], DryRun: req.DryRun})
		res.Plans = append(res.Plans, p)
		if err != nil {
			res.Failed = append(res.Failed, BulkFailed{Ref: ref, Error: err.Error()})
		} else if !req.DryRun {
			s.Fresh(ref) // re-read, so the page shows the result; a failed re-read only leaves old data
		}
	}
	return res, nil
}
