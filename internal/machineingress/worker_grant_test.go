package machineingress

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type workerGrantTransport func(*http.Request) (*http.Response, error)

func (f workerGrantTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWorkerGrantScopes(t *testing.T) {
	scope := WorkerScope{
		Binding: Binding{Version: 1, Tenant: uuid.NewString(), Bot: uuid.NewString(),
			Device: uuid.NewString(), Assignment: uuid.NewString(), Session: uuid.NewString()},
		Project: "fixture-project", Task: uuid.NewString(), Delivery: uuid.NewString(),
		Grant: uuid.NewString(), Generation: 3,
	}
	browser := BrowserGrant{
		Session: uuid.NewString(), Actions: []string{"navigate", "read_text"},
		Origins: []string{"https://127.0.0.1:8443"},
	}
	coding := CodingGrant{
		Repository: "fixture/repo", Issue: 19, BaseCommit: strings.Repeat("a", 40), MaxTokens: 128,
		Actions: []string{"checkout", "create_draft_pr"}, Destinations: []string{"https://api.github.com"},
	}
	sourceTask := uuid.NewString()
	change := func(view *workerGrantView) {}
	status := http.StatusOK
	calls := 0
	client := Client{
		Origin: "https://plane.test",
		HTTP: &http.Client{Transport: workerGrantTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != http.MethodPost || r.URL.String() !=
				"https://plane.test/api/v1/hypermesh/bots/"+scope.Bot+"/machine/worker-grant" ||
				r.Header.Get("Authorization") != "Bearer hm_msi_test" || r.Header.Get("X-Tenant-ID") != scope.Tenant {
				t.Fatalf("unexpected worker grant request")
			}
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			for key, value := range map[string]string{
				"device_id": scope.Device, "assignment_id": scope.Assignment, "session_id": scope.Session,
				"project_id": scope.Project, "task_id": scope.Task, "grant_id": scope.Grant, "delivery_id": scope.Delivery,
			} {
				if req[key] != value {
					t.Fatalf("request %s differs", key)
				}
			}
			if req["worker_generation"] != float64(scope.Generation) || len(req) != 11 {
				t.Fatalf("invalid grant request shape: %v", req)
			}
			planeScope := scope
			planeScope.Grant = ""
			view := workerGrantView{
				WorkerScope: planeScope, Request: req["request_id"].(string), SourceTask: sourceTask,
				Workspace: "/fixture/project", State: "active", Expires: time.Now().Add(5 * time.Second).UnixMilli(),
				Grant: workerGrant{ID: scope.Grant, Expires: time.Now().Add(time.Minute).UnixMilli(),
					Browser: &browser, Coding: &coding},
			}
			if req["command"] == "finish" {
				view.State = "completed"
			}
			change(&view)
			// Plane returns the ID inside the grant object, without a top-level grant_id.
			body, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(body, &obj); err != nil {
				t.Fatal(err)
			}
			delete(obj, "grant_id")
			body, _ = json.Marshal(obj)
			return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.test"}},
				Body: io.NopCloser(strings.NewReader(string(body)))}, nil
		})},
	}
	ctx := context.Background()
	query := WorkerGrantRequest{WorkerScope: scope, Kind: "browser"}
	got, err := client.ReadWorkerGrant(ctx, "hm_msi_test", query)
	if err != nil || got.Browser == nil || got.Browser.Session != browser.Session ||
		got.Coding != nil || got.Grant != scope.Grant || got.GrantExpires <= got.Expires {
		t.Fatalf("browser view differs: %+v, %v", got, err)
	}

	for name, mutate := range map[string]func(*workerGrantView){
		"nonce":      func(v *workerGrantView) { v.Request = uuid.NewString() },
		"device":     func(v *workerGrantView) { v.Device = uuid.NewString() },
		"generation": func(v *workerGrantView) { v.Generation++ },
		"project":    func(v *workerGrantView) { v.Project = "other" },
		"task":       func(v *workerGrantView) { v.Task = uuid.NewString() },
		"delivery":   func(v *workerGrantView) { v.Delivery = uuid.NewString() },
		"grant":      func(v *workerGrantView) { v.Grant.ID = uuid.NewString() },
		"paused":     func(v *workerGrantView) { v.State = "paused" },
		"expiry":     func(v *workerGrantView) { v.Expires = time.Now().Add(-time.Second).UnixMilli() },
		"deadline":   func(v *workerGrantView) { v.Grant.Expires = v.Expires - 1 },
		"no browser": func(v *workerGrantView) { v.Grant.Browser = nil },
	} {
		t.Run(name, func(t *testing.T) {
			change = mutate
			if _, err := client.ReadWorkerGrant(ctx, "hm_msi_test", query); err == nil {
				t.Fatal("changed worker grant accepted")
			}
		})
	}
	change = func(*workerGrantView) {}
	for _, rejected := range []int{http.StatusConflict, http.StatusForbidden, http.StatusTemporaryRedirect} {
		status = rejected
		before := calls
		if _, err := client.ReadWorkerGrant(ctx, "hm_msi_test", query); err == nil || calls != before+1 {
			t.Fatal("refusal or redirect was not terminal")
		}
	}
	status = http.StatusOK
	allowedBrowser := BrowserAction{Session: browser.Session, Origin: browser.Origins[0], Action: "navigate"}
	query.Browser = &allowedBrowser
	if _, err := client.ReadWorkerGrant(ctx, "hm_msi_test", query); err != nil {
		t.Fatal(err)
	}
	for _, denied := range []BrowserAction{
		{uuid.NewString(), allowedBrowser.Origin, "navigate"},
		{allowedBrowser.Session, "https://other.test", "navigate"},
		{allowedBrowser.Session, allowedBrowser.Origin, "execute_script"},
	} {
		query.Browser = &denied
		if _, err := client.ReadWorkerGrant(ctx, "hm_msi_test", query); err == nil {
			t.Fatal("out-of-scope browser action accepted")
		}
	}

	codingAction := RepositoryAction{
		Repository: coding.Repository, BaseCommit: coding.BaseCommit,
		Destination: coding.Destinations[0], Action: "create_draft_pr",
	}
	repoQuery := WorkerGrantRequest{WorkerScope: scope, Kind: "coding", Repository: &codingAction}
	got, err = client.ReadWorkerGrant(ctx, "hm_msi_test", repoQuery)
	if err != nil || got.Coding == nil || got.Coding.Repository != coding.Repository || got.Browser != nil {
		t.Fatalf("coding view differs: %+v, %v", got, err)
	}
	codingAction.Repository = "fixture/other"
	if _, err := client.ReadWorkerGrant(ctx, "hm_msi_test", repoQuery); err == nil {
		t.Fatal("out-of-scope repository accepted")
	}

	done, err := client.ReadWorkerGrant(ctx, "hm_msi_test", WorkerGrantRequest{WorkerScope: scope, Kind: "finish"})
	if err != nil || done.State != "completed" || done.Browser != nil || done.Coding != nil {
		t.Fatalf("unexpected completed view: %+v, %v", done, err)
	}
}
