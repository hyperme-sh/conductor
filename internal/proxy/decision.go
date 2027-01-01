package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
)

type routeOperation struct {
	transport  http.RoundTripper
	task, step string
	once       sync.Once
	model      string
}

type routeOperationKey struct{}

func (op *routeOperation) suggestion(ctx context.Context, class string, local bool, candidates []aiuditor.Candidate) string {
	op.once.Do(func() {
		task, err := uuid.Parse(op.task)
		if err != nil || task == uuid.Nil || len(candidates) == 0 {
			return
		}
		tenant, err := uuid.Parse(os.Getenv(aiuditor.ServiceTenantEnv))
		if err != nil || tenant == uuid.Nil {
			return
		}
		origin, token := os.Getenv("CONDUCTOR_AI_SERVICE_URL"), os.Getenv("CONDUCTOR_AI_SERVICE_TOKEN")
		destination, err := url.Parse(origin)
		if err != nil || token == "" || destination.Hostname() == "" || destination.User != nil {
			return
		}
		loopback := localReview(config.AIU{Mode: config.AIUModeHTTP, URL: origin})
		if destination.Scheme != "https" || (local && !loopback) {
			return
		}
		decisionClass := "decision.model_review"
		if os.Getenv("CONDUCTOR_AI_MODEL_SELECTION") == "true" {
			decisionClass = "decision.model_selection"
		}
		id := uuid.NewSHA1(tenant, []byte(decisionClass+"/"+task.String()+"/"+op.step)).String()
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		deadline, _ := ctx.Deadline()
		data, err := json.Marshal(map[string]any{
			"request_id": id, "decision_class": decisionClass, "deadline_at": deadline,
			"subject": map[string]any{"tenant_id": tenant, "task_id": task, "local_only": local},
			"input":   map[string]any{"prompt_class": class, "current_model": candidates[0].ModelID, "candidates": candidates},
		})
		if err != nil {
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(origin, "/")+"/internal/v1/decisions", bytes.NewReader(data))
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Tenant-ID", tenant.String())
		req.Header.Set("Content-Type", "application/json")
		client := http.Client{Transport: op.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		response, err := client.Do(req)
		if err != nil {
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return
		}
		raw, err := io.ReadAll(io.LimitReader(response.Body, 4097))
		if err != nil || len(raw) > 4096 {
			return
		}
		var reply struct {
			ID       string `json:"request_id"`
			Status   string `json:"status"`
			Replayed bool   `json:"replayed"`
			Result   struct {
				Model string `json:"model_id"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &reply) != nil || reply.ID != id || reply.Status != "suggested" || reply.Replayed {
			return
		}
		for _, candidate := range candidates {
			if candidate.ModelID == reply.Result.Model && candidate.Tier == candidates[0].Tier {
				op.model = candidate.ModelID
				return
			}
		}
	})
	return op.model
}

func optionalReview(r *http.Request, class string, candidates []config.Tier, allowed []string) {
	op, _ := r.Context().Value(routeOperationKey{}).(*routeOperation)
	if op == nil {
		return
	}
	var eligible []aiuditor.Candidate
	for _, tier := range candidates {
		if tier.Name != candidates[0].Name || (len(eligible) > 0 && tier.Model == candidates[0].Model) {
			continue
		}
		for _, model := range allowed {
			if model == tier.Model {
				item, err := policyCandidate(tier)
				if err != nil {
					return
				}
				eligible = append(eligible, item)
				break
			}
		}
	}
	if len(eligible) < 2 || eligible[0].ModelID != candidates[0].Model {
		return
	}
	choice := op.suggestion(r.Context(), class, r.Header.Get("X-Conductor-Local-Only") == "true", eligible)
	for i, tier := range candidates {
		if choice != "" && tier.Model == choice && tier.Name == candidates[0].Name {
			candidates[0], candidates[i] = candidates[i], candidates[0]
			return
		}
	}
}
