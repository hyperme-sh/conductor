package machineingress

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/capabilitydispatch"
)

// WorkerScope identifies one already delivered Plane task.
type WorkerScope struct {
	Binding
	Project    string `json:"project_id"`
	Task       string `json:"task_id"`
	Grant      string `json:"grant_id"`
	Delivery   string `json:"delivery_id"`
	Generation int    `json:"worker_generation"`
}

func (s WorkerScope) valid() bool {
	return s.Binding.Valid() && s.Enrollment == "" && canonicalID(s.Task) &&
		canonicalID(s.Grant) && canonicalID(s.Delivery) && s.Generation >= 1 &&
		s.Generation <= 256 && validWorkerProject.MatchString(s.Project)
}

var validWorkerProject = regexp.MustCompile(`^[!-~]{1,256}$`)
var workerRepo = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}/[a-z0-9_.-]{1,100}$`)
var workerRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)

type CodingGrant struct {
	Repository   string   `json:"repository"`
	Issue        int      `json:"issue_number"`
	BaseCommit   string   `json:"base_commit"`
	Actions      []string `json:"actions"`
	Destinations []string `json:"allowed_destinations"`
	MaxTokens    int      `json:"max_output_tokens"`
}

type BrowserGrant struct {
	Session string   `json:"browser_session_id"`
	Origins []string `json:"allowed_origins"`
	Actions []string `json:"actions"`
}

type BrowserAction struct {
	Session string `json:"browser_session_id"`
	Origin  string `json:"origin"`
	Action  string `json:"action"`
}

type RepositoryAction struct {
	Repository  string `json:"repository"`
	BaseCommit  string `json:"base_commit"`
	Destination string `json:"destination"`
	Action      string `json:"action"`
}

type WorkerGrantRequest struct {
	WorkerScope
	Kind       string            `json:"kind"`
	Browser    *BrowserAction    `json:"browser_action,omitempty"`
	Repository *RepositoryAction `json:"repository_action,omitempty"`
}

type workerGrant struct {
	ID      string        `json:"grant_id"`
	Expires int64         `json:"expires_at_ms"`
	Coding  *CodingGrant  `json:"coding,omitempty"`
	Browser *BrowserGrant `json:"browser,omitempty"`
}

type workerGrantView struct {
	WorkerScope
	Request    string      `json:"request_id"`
	SourceTask string      `json:"source_task_id"`
	Workspace  string      `json:"workspace"`
	Expires    int64       `json:"expires_at_ms"`
	State      string      `json:"state"`
	Grant      workerGrant `json:"grant"`
}

// WorkerGrantView exposes only the selected authority. It carries no credential
// or repository data on the browser path.
type WorkerGrantView struct {
	WorkerScope
	SourceTask   string        `json:"source_task_id"`
	Workspace    string        `json:"workspace"`
	Expires      int64         `json:"expires_at_ms"`
	GrantExpires int64         `json:"grant_expires_at_ms"`
	State        string        `json:"state"`
	Coding       *CodingGrant  `json:"coding,omitempty"`
	Browser      *BrowserGrant `json:"browser,omitempty"`
}

func validList(values []string, limit int, allow func(string) bool) bool {
	if len(values) == 0 || len(values) > limit {
		return false
	}
	seen := map[string]bool{}
	for _, value := range values {
		if seen[value] || !allow(value) {
			return false
		}
		seen[value] = true
	}
	return true
}

func browserOrigin(value string) bool {
	if len(value) > 256 || !validWorkerProject.MatchString(value) {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		value == "https://"+u.Host && u.Host == strings.ToLower(u.Host) &&
		!strings.ContainsAny(u.Host, "*%\\") && u.Port() != "443" && u.Port() != "0"
}

func oneOf(values ...string) func(string) bool {
	return func(value string) bool { return slices.Contains(values, value) }
}

func (g *BrowserGrant) valid() bool {
	return g != nil && canonicalID(g.Session) && validList(g.Origins, 8, browserOrigin) &&
		validList(g.Actions, 2, oneOf("navigate", "read_text"))
}

func (g *CodingGrant) valid() bool {
	if g == nil || !workerRepo.MatchString(g.Repository) || !workerRevision.MatchString(g.BaseCommit) ||
		g.BaseCommit == strings.Repeat("0", 40) || g.Issue < 1 || g.Issue > 1<<31-1 ||
		g.MaxTokens < 1 || g.MaxTokens > 32768 {
		return false
	}
	_, repo, _ := strings.Cut(g.Repository, "/")
	return repo != "." && repo != ".." &&
		validList(g.Actions, 4, oneOf("checkout", "push_branch", "create_draft_pr", "read_ci")) &&
		validList(g.Destinations, 2, oneOf("https://github.com", "https://api.github.com"))
}

func (r WorkerGrantRequest) command() string {
	switch r.Kind {
	case "browser":
		if r.Repository == nil {
			return "check"
		}
	case "coding":
		if r.Browser == nil {
			return "check"
		}
	case "finish":
		if r.Browser == nil && r.Repository == nil {
			return "finish"
		}
	}
	return ""
}

func validWorkerWorkspace(workspace string) bool {
	return len(workspace) <= 4096 && workspace != "/" && path.IsAbs(workspace) &&
		path.Clean(workspace) == workspace && !strings.ContainsAny(workspace, "\x00\r\n")
}

// ReadWorkerGrant checks the same authority immediately before each scoped
// action. It neither launches a browser nor holds its credentials.
func (c Client) ReadWorkerGrant(ctx context.Context, token string, query WorkerGrantRequest) (WorkerGrantView, error) {
	command := query.command()
	if c.remote() || !ValidOrigin(c.Origin) || !query.WorkerScope.valid() || command == "" ||
		!strings.HasPrefix(token, "hm_msi_") || len(token) <= len("hm_msi_") || len(token) > 4096 ||
		strings.ContainsAny(token, " \t\r\n") {
		return WorkerGrantView{}, refused
	}
	nonce := uuid.NewString()
	request := struct {
		Version    int    `json:"version"`
		Request    string `json:"request_id"`
		Device     string `json:"device_id"`
		Assignment string `json:"assignment_id"`
		Session    string `json:"session_id"`
		Project    string `json:"project_id"`
		Task       string `json:"task_id"`
		Grant      string `json:"grant_id"`
		Delivery   string `json:"delivery_id"`
		Generation int    `json:"worker_generation"`
		Command    string `json:"command"`
	}{1, nonce, query.Device, query.Assignment, query.Session, query.Project,
		query.Task, query.Grant, query.Delivery, query.Generation, command}
	raw, err := json.Marshal(request)
	if err != nil {
		return WorkerGrantView{}, refused
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	target := strings.TrimRight(c.Origin, "/") + "/api/v1/hypermesh/bots/" + query.Bot + "/machine/worker-grant"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return WorkerGrantView{}, refused
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant-ID", query.Tenant)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		return WorkerGrantView{}, refused
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return WorkerGrantView{}, refused
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	var view workerGrantView
	if err != nil || len(body) > 16384 || capabilitydispatch.Decode(body, &view) != nil {
		return WorkerGrantView{}, refused
	}
	now := time.Now()
	state := "active"
	if command == "finish" {
		state = "completed"
	}
	// Plane returns the grant ID only inside grant. The echoed binding carries
	// the device, assignment, worker generation, task, and delivery separately.
	if view.WorkerScope.Grant != "" {
		return WorkerGrantView{}, refused
	}
	view.WorkerScope.Grant = view.Grant.ID
	if view.Request != nonce || view.WorkerScope != query.WorkerScope ||
		!canonicalID(view.SourceTask) || !validWorkerWorkspace(view.Workspace) ||
		view.State != state || view.Expires <= now.UnixMilli() ||
		view.Expires > now.Add(11*time.Second).UnixMilli() || view.Expires > view.Grant.Expires {
		return WorkerGrantView{}, refused
	}
	out := WorkerGrantView{
		WorkerScope: query.WorkerScope, SourceTask: view.SourceTask, Workspace: view.Workspace,
		Expires: view.Expires, GrantExpires: view.Grant.Expires, State: state,
	}
	switch query.Kind {
	case "browser":
		grant := view.Grant.Browser
		if !grant.valid() || query.Browser != nil && (query.Browser.Session != grant.Session ||
			!slices.Contains(grant.Origins, query.Browser.Origin) ||
			!slices.Contains(grant.Actions, query.Browser.Action)) {
			return WorkerGrantView{}, refused
		}
		out.Browser = grant
	case "coding":
		grant := view.Grant.Coding
		if !grant.valid() || query.Repository != nil && (query.Repository.Repository != grant.Repository ||
			query.Repository.BaseCommit != grant.BaseCommit ||
			!slices.Contains(grant.Actions, query.Repository.Action) ||
			!slices.Contains(grant.Destinations, query.Repository.Destination)) {
			return WorkerGrantView{}, refused
		}
		out.Coding = grant
	}
	return out, nil
}
