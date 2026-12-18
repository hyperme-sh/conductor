package machineingress

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"reflect"
	"time"

	"github.com/hyperme-sh/hypermesh-conductor/internal/capabilitydispatch"
	"github.com/hyperme-sh/hypermesh-conductor/internal/localtransport"
)

// WorkerRun selects one fixed sequence on a previously placed and claimed task.
// The operation key is the committed delivery plus the kind and step, never a
// fresh identifier supplied by a retrying caller.
type WorkerRun struct {
	WorkerScope
	Kind       string `json:"kind"`
	Repository string `json:"repository,omitempty"`
	Base       string `json:"base_commit,omitempty"`
	Issue      int    `json:"issue_number,omitempty"`
	SessionID  string `json:"browser_session_id,omitempty"`
	Origin     string `json:"origin,omitempty"`
}

type workerStep struct {
	WorkerGrantRequest
	Source    string `json:"source_task_id"`
	Workspace string `json:"workspace"`
	Key       string `json:"operation_id"`
	Deadline  int64  `json:"expires_at_ms"`
	Issue     int    `json:"issue_number,omitempty"`
	Tokens    int    `json:"max_output_tokens,omitempty"`
	Scratch   int    `json:"scratch_bytes"`
}

type WorkerProgress struct {
	Key        string `json:"operation_id"`
	Task       string `json:"source_task_id"`
	State      string `json:"state"`
	Checkpoint string `json:"checkpoint_id"`
	Revision   string `json:"revision,omitempty"`
	Draft      int    `json:"draft_pr,omitempty"`
	CI         string `json:"ci,omitempty"`
	Artifact   string `json:"private_artifact_id,omitempty"`
}

type workerBroker func(context.Context, string, workerStep) (WorkerProgress, error)
type grantCheck func(context.Context, WorkerGrantRequest) (WorkerGrantView, error)

func (r WorkerRun) steps() []WorkerGrantRequest {
	if !r.WorkerScope.valid() {
		return nil
	}
	var steps []WorkerGrantRequest
	switch r.Kind {
	case "coding":
		if r.Issue < 1 || !workerRepo.MatchString(r.Repository) || !workerRevision.MatchString(r.Base) || r.SessionID != "" || r.Origin != "" {
			return nil
		}
		for _, action := range []string{"checkout", "push_branch", "create_draft_pr", "read_ci"} {
			dst := "https://github.com"
			if action == "create_draft_pr" || action == "read_ci" {
				dst = "https://api.github.com"
			}
			steps = append(steps, WorkerGrantRequest{WorkerScope: r.WorkerScope, Kind: r.Kind, Repository: &RepositoryAction{r.Repository, r.Base, dst, action}})
		}
	case "browser":
		if !canonicalID(r.SessionID) || !browserOrigin(r.Origin) || r.Repository != "" || r.Base != "" || r.Issue != 0 {
			return nil
		}
		for _, action := range []string{"navigate", "read_text"} {
			steps = append(steps, WorkerGrantRequest{WorkerScope: r.WorkerScope, Kind: r.Kind, Browser: &BrowserAction{r.SessionID, r.Origin, action}})
		}
	}
	return steps
}

func (r WorkerRun) run(ctx context.Context, check grantCheck, broker workerBroker) (WorkerProgress, error) {
	steps := r.steps()
	if len(steps) == 0 {
		return WorkerProgress{}, refused
	}
	ctx, stop := context.WithTimeout(ctx, OperationTimeout)
	defer stop()
	var last WorkerProgress
	var workspace, source string
	for _, q := range steps {
		view, err := check(ctx, q)
		if err != nil || view.WorkerScope != r.WorkerScope || view.State != "active" || ctx.Err() != nil {
			return last, refused
		}
		if workspace == "" {
			workspace, source = view.Workspace, view.SourceTask
		}
		if view.Workspace != workspace || view.SourceTask != source {
			return last, refused
		}
		deadline := time.UnixMilli(view.Expires)
		if !time.Now().Before(deadline) {
			return last, refused
		}
		step := workerStep{WorkerGrantRequest: q, Source: source, Workspace: workspace, Deadline: view.Expires, Scratch: 256 << 20}
		var action string
		if q.Repository != nil {
			if view.Coding == nil || view.Coding.Issue != r.Issue {
				return last, refused
			}
			action = q.Repository.Action
			step.Issue, step.Tokens = r.Issue, view.Coding.MaxTokens
		} else {
			action = q.Browser.Action
		}
		step.Key = r.Delivery + "/" + r.Kind + "/" + action
		bounded, cancel := context.WithDeadline(ctx, deadline)
		progress, err := broker(bounded, "lookup", step)
		if err == nil && progress.State == "absent" && progress.Key == step.Key && progress.Task == source && bounded.Err() == nil {
			// The broker must atomically claim this key before a side effect. A lost
			// response stops the sequence. The next invocation starts with lookup.
			current, checkErr := check(bounded, q)
			if checkErr != nil || current.WorkerScope != view.WorkerScope || current.State != "active" || current.Workspace != workspace || current.SourceTask != source || current.Expires < view.Expires || !reflect.DeepEqual(current.Coding, view.Coding) || !reflect.DeepEqual(current.Browser, view.Browser) || bounded.Err() != nil {
				cancel()
				return last, refused
			}
			progress, err = broker(bounded, "submit", step)
		}
		expired := bounded.Err() != nil || !time.Now().Before(deadline)
		cancel()
		if err != nil || expired || progress.Key != step.Key || progress.Task != source || progress.State != "committed" || !canonicalID(progress.Checkpoint) {
			return last, refused
		}
		if r.Kind == "browser" {
			if progress.Revision != "" || progress.Draft != 0 || progress.CI != "" || action == "read_text" && !canonicalID(progress.Artifact) || action == "navigate" && progress.Artifact != "" {
				return last, refused
			}
		} else {
			if progress.Artifact != "" || !workerRevision.MatchString(progress.Revision) || progress.Draft < 0 || progress.Draft > 2147483647 {
				return last, refused
			}
			if action == "checkout" && progress.Revision != r.Base || action == "create_draft_pr" && (progress.Draft == 0 || progress.Revision != last.Revision) || action == "read_ci" && (progress.Draft != last.Draft || progress.Revision != last.Revision) {
				return last, refused
			}
			if progress.CI != "" && !oneOf("pending", "success", "failure", "cancelled")(progress.CI) || action == "read_ci" && progress.CI == "" {
				return last, refused
			}
		}
		last = progress
	}
	return last, nil
}

// RunWorker sends only bounded instructions over an owner-controlled local
// socket. The machine credential is confined to Plane.
func (c Client) RunWorker(ctx context.Context, token, socket string, r WorkerRun) (WorkerProgress, error) {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return localtransport.DialContext(ctx, socket)
	}}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return r.run(ctx, func(ctx context.Context, q WorkerGrantRequest) (WorkerGrantView, error) {
		return c.ReadWorkerGrant(ctx, token, q)
	}, func(ctx context.Context, command string, step workerStep) (WorkerProgress, error) {
		body, _ := json.Marshal(step)
		req, err := http.NewRequestWithContext(ctx, "POST", "http://worker.local/v1/worker/"+command, bytes.NewReader(body))
		if err != nil {
			return WorkerProgress{}, refused
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return WorkerProgress{}, refused
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		var result WorkerProgress
		if err != nil || resp.StatusCode != 200 || len(raw) > 4096 || capabilitydispatch.Decode(raw, &result) != nil {
			return WorkerProgress{}, refused
		}
		return result, nil
	})
}
