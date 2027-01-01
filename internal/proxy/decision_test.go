package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
	"github.com/hyperme-sh/hypermesh-conductor/internal/routing"
)

func TestSingleEligibleRouteSkipsAdvice(t *testing.T) {
	t.Setenv("CONDUCTOR_AI_MODEL_SELECTION", "true")
	t.Setenv("CONDUCTOR_AI_SERVICE_TOKEN", "fixture")
	t.Setenv("CONDUCTOR_AI_SERVICE_URL", "https://advice.invalid")
	cfg, dir := serviceConfig(t, "http://localhost")
	authority := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"local-small"},{"model_id":"frontier"}]}}`))
	}))
	defer authority.Close()
	cfg.AIU.Mode = config.AIUModeHTTP
	cfg.AIU.URL = authority.URL + "/api/v1/aiuditor/review"
	p := New(cfg, aiuditor.ProductionHTTP{URL: cfg.AIU.URL, Client: authority.Client()}, openJournal(t, dir))
	task := uuid.NewString()
	op := &routeOperation{task: task, step: "step", transport: adviceTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("single-model tier requested advice")
		return nil, nil
	})}
	req := request("/v1/chat/completions", "parse", task, "step", "", `{"messages":[{"role":"user","content":"hello"}]}`)
	req = req.WithContext(context.WithValue(req.Context(), routeOperationKey{}, op))
	selected, err := p.reviewChoice(req, "openai.chat", []byte(`{"messages":[{"role":"user","content":"hello"}]}`), false, routing.Decision{JobClass: "parse", Reason: "default"}, cfg.Cheap)
	if err != nil || selected.Model != "local-small" {
		t.Fatalf("route %q: %v", selected.Model, err)
	}
}

func TestOptionalDecision(t *testing.T) {
	t.Setenv("CONDUCTOR_AI_MODEL_SELECTION", "false")
	for _, status := range []string{"suggested", "refused", "invalid_output", "outside", "replay", "unavailable"} {
		t.Run(status, func(t *testing.T) {
			tenant, task := uuid.NewString(), uuid.NewString()
			t.Setenv(aiuditor.ServiceTenantEnv, tenant)
			t.Setenv("CONDUCTOR_AI_SERVICE_TOKEN", "synthetic")
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("X-Tenant-ID") != tenant || r.URL.Path != "/internal/v1/decisions" {
					t.Error("identity or path")
				}
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["decision_class"] != "decision.model_review" {
					t.Error("request")
				}
				subject, ok := body["subject"].(map[string]any)
				if !ok || subject["tenant_id"] != tenant || subject["task_id"] != task {
					t.Error("decision must use the linked tenant and task")
				}
				if status == "unavailable" {
					json.NewEncoder(w).Encode(map[string]any{"request_id": body["request_id"], "status": status})
					return
				}
				outcome, model := status, "a"
				if status == "outside" {
					outcome, model = "suggested", "b"
				}
				if status == "replay" {
					outcome = "suggested"
				}
				json.NewEncoder(w).Encode(map[string]any{"request_id": body["request_id"], "status": outcome, "replayed": status == "replay", "result": map[string]string{"model_id": model}})
			}))
			defer server.Close()
			t.Setenv("CONDUCTOR_AI_SERVICE_URL", server.URL)
			op := routeOperation{transport: server.Client().Transport, task: task, step: "s1"}
			for i := 0; i < 2; i++ {
				got := op.suggestion(context.Background(), "chat", false, []aiuditor.Candidate{{Tier: "cheap", ModelID: "a"}})
				if (status == "suggested" && got != "a") || (status != "suggested" && got != "") {
					t.Fatalf("unexpected choice %q", got)
				}
			}
			if calls.Load() != 1 {
				t.Error("repeated decision")
			}
		})
	}
}

type adviceTransport func(*http.Request) (*http.Response, error)

func (f adviceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDecisionDestination(t *testing.T) {
	t.Setenv(aiuditor.ServiceTenantEnv, uuid.NewString())
	t.Setenv("CONDUCTOR_AI_SERVICE_TOKEN", "fixture")
	for _, target := range []struct {
		url   string
		local bool
	}{
		{"http://remote.invalid", false}, {"http://127.0.0.1", true},
		{"http://localhost", false}, {"https://remote.invalid", true},
	} {
		t.Setenv("CONDUCTOR_AI_SERVICE_URL", target.url)
		op := routeOperation{task: uuid.NewString(), step: "s1", transport: adviceTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected transport for ", target.url)
			return nil, nil
		})}
		if got := op.suggestion(context.Background(), "chat", target.local, []aiuditor.Candidate{{Tier: "cheap", ModelID: "a"}}); got != "" {
			t.Fatal(got)
		}
	}
}

func TestSelectOnlyPermittedModelOnce(t *testing.T) {
	t.Setenv("CONDUCTOR_AI_MODEL_SELECTION", "true")
	t.Setenv(aiuditor.ServiceTenantEnv, uuid.NewString())
	t.Setenv("CONDUCTOR_AI_SERVICE_TOKEN", "fixture")
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["decision_class"] != "decision.model_selection" {
			t.Error("wrong decision class")
		}
		json.NewEncoder(w).Encode(map[string]any{"request_id": body["request_id"], "status": "suggested", "result": map[string]string{"model_id": "b"}})
	}))
	defer server.Close()
	t.Setenv("CONDUCTOR_AI_SERVICE_URL", server.URL)
	op := routeOperation{transport: server.Client().Transport, task: uuid.NewString(), step: "s1"}
	candidates := []aiuditor.Candidate{{ModelID: "a", Tier: "cheap"}, {ModelID: "b", Tier: "cheap"}}
	for i := 0; i < 2; i++ {
		if got := op.suggestion(context.Background(), "chat", false, candidates); got != "b" {
			t.Fatal(got)
		}
	}
	if calls.Load() != 1 {
		t.Error("repeated selection")
	}
}
