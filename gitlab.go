package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// gql runs one GraphQL request with glab's own login (see postNow): mrdash never asks for or
// stores a token of its own.
func gql(ctx context.Context, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	raw, err := post(ctx, body)
	if err != nil {
		return err
	}
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("graphql response: %w", err)
	}
	if len(resp.Errors) > 0 {
		msgs := make([]string, len(resp.Errors))
		for i, e := range resp.Errors {
			msgs[i] = e.Message
		}
		return fmt.Errorf("graphql: %s", strings.Join(msgs, "; "))
	}
	return json.Unmarshal(resp.Data, out)
}

// post sends one GraphQL body, after its turn in the rate limiter shared by all mrdash processes.
func post(ctx context.Context, body []byte) ([]byte, error) {
	t0 := time.Now()
	if err := waitTurn(ctx); err != nil {
		return nil, err
	}
	t1 := time.Now()
	raw, err := postNow(body)
	limited(err, raw)
	if timingOn() {
		log.Printf("timing: graphql interactive=%v wait=%s call=%s op=%q", isInteractive(ctx), t1.Sub(t0).Round(time.Millisecond), time.Since(t1).Round(time.Millisecond), opName(body))
	}
	return raw, err
}

// opName is the first words of a GraphQL body, for timing logs.
func opName(body []byte) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	return s[:min(len(s), 60)]
}

// limited feeds a 429 (or its absence) back to the shared limiter.
func limited(err error, raw []byte) {
	if isRateLimited(err, raw) {
		reportRateLimited()
	} else if err == nil {
		reportOK()
	}
}

// postNow sends one GraphQL body: straight to GitLab over one shared HTTP client with glab's
// token (see direct.go), or through `glab api` when that token is not there. MRDASH_GRAPHQL_URL
// points it at a fake GitLab (tests only).
func postNow(body []byte) ([]byte, error) {
	if u := os.Getenv("MRDASH_GRAPHQL_URL"); u != "" {
		return send("POST", u, "", body)
	}
	if raw, err, ok := direct("POST", "graphql", body); ok {
		return raw, err
	}
	cmd := exec.Command("glab", "api", "--hostname", gitlabHost, "../graphql", "-X", "POST", "-H", "Content-Type: application/json", "--input", "-")
	cmd.Stdin = bytes.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("glab api: %v: %s %s", err, strings.TrimSpace(stderr.String()), raw)
	}
	return raw, nil
}

// rest sends one REST write that GraphQL cannot do (rebase, cancel auto-merge). path has no
// leading slash and no /api/v4/ prefix; the project in it is URL-encoded. MRDASH_GRAPHQL_URL
// points it at the same origin of the fake GitLab (tests only).
// Any non-2xx answer is an error that carries the body.
func rest(ctx context.Context, method, path string) ([]byte, error) {
	if err := waitTurn(ctx); err != nil {
		return nil, err
	}
	raw, err := restNow(method, path)
	limited(err, raw)
	return raw, err
}

func restNow(method, path string) ([]byte, error) {
	if u := os.Getenv("MRDASH_GRAPHQL_URL"); u != "" {
		base, err := url.Parse(u)
		if err != nil {
			return nil, err
		}
		return send(method, base.Scheme+"://"+base.Host+"/api/v4/"+path, "", nil)
	}
	if raw, err, ok := direct(method, "v4/"+path, nil); ok {
		return raw, err
	}
	cmd := exec.Command("glab", "api", "--hostname", gitlabHost, path, "-X", method)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output() // glab exits non-zero on an HTTP error
	if err != nil {
		return nil, fmt.Errorf("glab api %s %s: %v: %s %s", method, path, err, strings.TrimSpace(stderr.String()), raw)
	}
	return raw, nil
}

type gqlUser struct {
	Username  string `json:"username"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl"`
}

type gqlMR struct {
	ID                  string  `json:"id"`
	IID                 string  `json:"iid"`
	Title               string  `json:"title"`
	WebURL              string  `json:"webUrl"`
	State               string  `json:"state"`
	Draft               bool    `json:"draft"`
	CreatedAt           string  `json:"createdAt"`
	UpdatedAt           string  `json:"updatedAt"`
	MergedAt            *string `json:"mergedAt"`
	Author              gqlUser `json:"author"`
	DetailedMergeStatus string  `json:"detailedMergeStatus"`
	Conflicts           bool    `json:"conflicts"`
	AutoMergeEnabled    bool    `json:"autoMergeEnabled"`
	AutoMergeStrategy   *string `json:"autoMergeStrategy"`
	MergeTrainIndex     *int    `json:"mergeTrainIndex"`
	MergeTrainCar       *struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"mergeTrainCar"`
	HeadPipeline *struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"headPipeline"`
	DiffHeadSha                  string   `json:"diffHeadSha"`
	DivergedFromTargetBranch     bool     `json:"divergedFromTargetBranch"`
	RebaseInProgress             bool     `json:"rebaseInProgress"`
	AvailableAutoMergeStrategies []string `json:"availableAutoMergeStrategies"`
	UserPermissions              struct {
		CanMerge           bool `json:"canMerge"`
		PushToSourceBranch bool `json:"pushToSourceBranch"`
		UpdateMergeRequest bool `json:"updateMergeRequest"`
	} `json:"userPermissions"`
	ApprovalsLeft *int `json:"approvalsLeft"`
	Approved      bool `json:"approved"`
	ApprovalState struct {
		Rules []struct {
			Name              string `json:"name"`
			Type              string `json:"type"`
			Approved          bool   `json:"approved"`
			ApprovalsRequired int    `json:"approvalsRequired"`
			ApprovedBy        struct {
				Nodes []gqlUser `json:"nodes"`
			} `json:"approvedBy"`
			EligibleApprovers []gqlUser `json:"eligibleApprovers"`
		} `json:"rules"`
	} `json:"approvalState"`
	Reviewers struct {
		Nodes []struct {
			gqlUser
			Interaction struct {
				ReviewState string `json:"reviewState"`
				Approved    bool   `json:"approved"`
			} `json:"mergeRequestInteraction"`
		} `json:"nodes"`
	} `json:"reviewers"`
	ResolvableDiscussions int `json:"resolvableDiscussionsCount"`
	ResolvedDiscussions   int `json:"resolvedDiscussionsCount"`
	Notes                 struct {
		Nodes []gqlNote `json:"nodes"`
	} `json:"notes"`
	// Comments holds the newest user comments, where the topic comment lives; Notes is
	// capped at 100 and busy MRs have more.
	Comments struct {
		Nodes []gqlNote `json:"nodes"`
	} `json:"comments"`
	// Discussions is only filled by threadsQuery.
	Discussions gqlDiscussions `json:"discussions"`
}

type gqlDiscussions struct {
	PageInfo struct {
		HasNextPage bool `json:"hasNextPage"`
	} `json:"pageInfo"`
	Nodes []struct {
		ID         string `json:"id"`
		Resolvable bool   `json:"resolvable"`
		Resolved   bool   `json:"resolved"`
		Notes      struct {
			Nodes []gqlNote `json:"nodes"`
		} `json:"notes"`
	} `json:"nodes"`
}

type gqlNote struct {
	ID        string  `json:"id"`
	System    bool    `json:"system"`
	Body      string  `json:"body"`
	URL       string  `json:"url"`
	CreatedAt string  `json:"createdAt"`
	Author    gqlUser `json:"author"`
	Meta      *struct {
		Action string `json:"action"`
	} `json:"systemNoteMetadata"`
}

type mrPage struct {
	Project struct {
		MergeRequests struct {
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []gqlMR `json:"nodes"`
		} `json:"mergeRequests"`
	} `json:"project"`
}

const mrFields = `id iid title webUrl state draft createdAt updatedAt mergedAt author{username name avatarUrl}
detailedMergeStatus conflicts autoMergeEnabled autoMergeStrategy mergeTrainIndex mergeTrainCar{id status}
headPipeline{id status} approvalsLeft approved
diffHeadSha divergedFromTargetBranch rebaseInProgress availableAutoMergeStrategies
userPermissions{canMerge pushToSourceBranch updateMergeRequest}
approvalState{ rules{ name type approved approvalsRequired approvedBy{nodes{username}} eligibleApprovers{username} } }
reviewers{nodes{username name avatarUrl mergeRequestInteraction{reviewState approved}}}
resolvableDiscussionsCount resolvedDiscussionsCount`

// Opening the MRs takes two steps. A single query with all fields costs GitLab ~150 ms per MR,
// one after the other (5-9 s for 48 MRs); the light list is fast (<1 s) and the heavy fields
// are then fetched in parallel chunks (~3 s). first: $n keeps each chunk under the complexity limit.
const openIIDsQuery = `query($p: ID!, $after: String, $first: Int) { project(fullPath: $p) {
 mergeRequests(state: opened, first: $first, after: $after) { pageInfo{hasNextPage endCursor} nodes { iid author{username} } } } }`

const openByIIDsQuery = `query($p: ID!, $iids: [String!], $n: Int) { project(fullPath: $p) {
 mergeRequests(iids: $iids, first: $n) { nodes { ` + mrFields + ` } } } }`

// Merged MRs only feed the topic view, so they carry fewer fields and only user comments.
const mergedMRsQuery = `query($p: ID!, $after: String, $since: Time, $before: Time, $first: Int) { project(fullPath: $p) {
 mergeRequests(state: merged, mergedAfter: $since, mergedBefore: $before, first: $first, after: $after) { pageInfo{hasNextPage endCursor} nodes {
  id iid title webUrl state draft createdAt updatedAt mergedAt author{username name avatarUrl}
  notes(last: 40, filter: ONLY_COMMENTS) { nodes { id system body createdAt author{username} } } } } } }`

const notesQuery = `query($p: ID!, $iids: [String!]) { project(fullPath: $p) {
 mergeRequests(iids: $iids, first: 25) { nodes { iid
  notes(first: 100, filter: ONLY_ACTIVITY) { nodes { id system body createdAt author{username} systemNoteMetadata{action} } }
  comments: notes(last: 50, filter: ONLY_COMMENTS) { nodes { id system body createdAt author{username} } } } } } }`

// threadsQuery reads the first note of each discussion; 10 iids per call fits GitLab's complexity limit.
const threadsQuery = `query($p: ID!, $iids: [String!]) { project(fullPath: $p) {
 mergeRequests(iids: $iids, first: 10) { nodes { iid discussions(first: 100) { pageInfo{hasNextPage} nodes { id resolvable resolved notes(first: 1) { nodes { id url body author{username name avatarUrl} } } } } } } } }`

// fetchThreads returns the discussions per iid. Callers pass at most 10 iids.
func fetchThreads(ctx context.Context, project string, iids []string) (map[string]gqlDiscussions, error) {
	out := map[string]gqlDiscussions{}
	err := splitRetry(iids, func(c []string) error {
		var page mrPage
		if err := gql(ctx, threadsQuery, map[string]any{"p": project, "iids": c}, &page); err != nil {
			return fmt.Errorf("%s threads: %w", project, err)
		}
		for _, mr := range page.Project.MergeRequests.Nodes {
			out[mr.IID] = mr.Discussions
		}
		return nil
	})
	return out, err
}

// fetchMRs pages through a project's MRs, first MRs per page. On a GitLab timeout the same page
// is asked again after a short wait with half the size (never below minPage); the smaller size
// stays for the rest of the list. At minPage one more plain retry, then it gives up.
func fetchMRs(project, query string, first int, vars map[string]any) ([]gqlMR, error) {
	var all []gqlMR
	var after any
	for {
		v := map[string]any{"p": project, "after": after, "first": first}
		maps.Copy(v, vars)
		var page mrPage
		err := gql(context.Background(), query, v, &page)
		if isOverloaded(err) && first > minPage {
			backoff()
			first = max(first/2, minPage)
			continue
		}
		if isOverloaded(err) {
			backoff()
			err = gql(context.Background(), query, v, &page)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", project, err)
		}
		mrs := page.Project.MergeRequests
		all = append(all, mrs.Nodes...)
		if !mrs.PageInfo.HasNextPage {
			return all, nil
		}
		after = mrs.PageInfo.EndCursor
	}
}

// fetchOpenChunk reads the full fields of at most openChunk open MRs.
func fetchOpenChunk(project string, iids []string) ([]gqlMR, error) {
	var out []gqlMR
	err := splitRetry(iids, func(c []string) error {
		var page mrPage
		if err := gql(context.Background(), openByIIDsQuery, map[string]any{"p": project, "iids": c, "n": len(c)}, &page); err != nil {
			return fmt.Errorf("%s: %w", project, err)
		}
		out = append(out, page.Project.MergeRequests.Nodes...)
		return nil
	})
	return out, err
}

func fetchNotes(project string, iids []string) (map[string][]gqlNote, error) {
	out := map[string][]gqlNote{}
	err := splitRetry(iids, func(c []string) error {
		var page mrPage
		if err := gql(context.Background(), notesQuery, map[string]any{"p": project, "iids": c}, &page); err != nil {
			return fmt.Errorf("%s notes: %w", project, err)
		}
		for _, mr := range page.Project.MergeRequests.Nodes {
			out[mr.IID] = append(mr.Notes.Nodes, mr.Comments.Nodes...)
		}
		return nil
	})
	return out, err
}

func currentUser() (string, error) {
	var r struct {
		CurrentUser struct{ Username string } `json:"currentUser"`
	}
	err := gql(context.Background(), `query { currentUser { username } }`, nil, &r)
	return r.CurrentUser.Username, err
}

const setReviewersMutation = `mutation($p: ID!, $iid: String!, $users: [String!]!) {
 mergeRequestSetReviewers(input: {projectPath: $p, iid: $iid, reviewerUsernames: $users, operationMode: REPLACE}) {
  errors mergeRequest { reviewers { nodes { username } } } } }`

// mergeAcceptMutation without $strategy merges now; with it GitLab sets auto-merge or joins the train.
// $sha is the head the user saw: GitLab refuses when the branch moved since.
const mergeAcceptMutation = `mutation($p: ID!, $iid: String!, $sha: String!, $strategy: MergeStrategyEnum) {
 mergeRequestAccept(input: {projectPath: $p, iid: $iid, sha: $sha, strategy: $strategy}) {
  errors mergeRequest { state } } }`

const setDraftMutation = `mutation($p: ID!, $iid: String!, $draft: Boolean!) {
 mergeRequestSetDraft(input: {projectPath: $p, iid: $iid, draft: $draft}) { errors mergeRequest { draft } } }`

// pipelineRetry retries the failed jobs of one pipeline.
const pipelineRetryMutation = `mutation($id: CiPipelineID!) {
 pipelineRetry(input: {id: $id}) { errors pipeline { id status } } }`

const oneMRQuery = `query($p: ID!, $iid: String!) { project(fullPath: $p) { mergeRequest(iid: $iid) { ` + mrFields + `
 notes(first: 100, filter: ONLY_ACTIVITY) { nodes { id system body createdAt author{username} systemNoteMetadata{action} } }
 comments: notes(last: 50, filter: ONLY_COMMENTS) { nodes { id system body createdAt author{username} } } } } }`

var errNotFound = errors.New("not found")

func fetchOne(ctx context.Context, project, iid string) (gqlMR, error) {
	var r struct {
		Project struct {
			MergeRequest *gqlMR `json:"mergeRequest"`
		} `json:"project"`
	}
	if err := gql(ctx, oneMRQuery, map[string]any{"p": project, "iid": iid}, &r); err != nil {
		return gqlMR{}, err
	}
	if r.Project.MergeRequest == nil {
		return gqlMR{}, fmt.Errorf("%s!%s %w", project, iid, errNotFound)
	}
	return *r.Project.MergeRequest, nil
}
