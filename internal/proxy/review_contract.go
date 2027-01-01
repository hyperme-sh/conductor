package proxy

import (
	"context"
	"net/http"
	"net/url"
	"slices"

	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
	"github.com/hyperme-sh/hypermesh-conductor/internal/routing"
	"github.com/hyperme-sh/hypermesh-conductor/internal/spendlimit"
)

const harnessFlagsHeader = "X-Conductor-AIuditor-Flags"

type harnessFlagsKey struct{}
type reviewConversationKey struct{}

// Capture harness metadata before filtering headers. Retries inherit the context.
func withReviewConversation(r *http.Request) *http.Request {
	const header = "X-Conductor-Conversation"
	id := r.Header.Get(header)
	if id == "" {
		return r
	}
	clean := r.WithContext(context.WithValue(r.Context(), reviewConversationKey{}, id))
	clean.Header = r.Header.Clone()
	clean.Header.Del(header)
	return clean
}

// harnessFlagWriter stamps X-Conductor-AIuditor-Flags on the first response write.
type harnessFlagWriter struct {
	http.ResponseWriter
	request **http.Request
	stamped bool
}

func wrapHarnessFlagWriter(w http.ResponseWriter, request **http.Request) http.ResponseWriter {
	if request == nil || *request == nil {
		return w
	}
	if existing := findHarnessFlagWriter(w); existing != nil {
		existing.request = request
		existing.stamped = false
		return w
	}
	return &harnessFlagWriter{ResponseWriter: w, request: request}
}

func (h *harnessFlagWriter) Unwrap() http.ResponseWriter { return h.ResponseWriter }

func (h *harnessFlagWriter) ensureStamped() {
	if h.stamped || h.request == nil || *h.request == nil {
		return
	}
	stampHarnessFlags(h.ResponseWriter, *h.request)
	h.stamped = true
}

func (h *harnessFlagWriter) WriteHeader(statusCode int) {
	h.ensureStamped()
	h.ResponseWriter.WriteHeader(statusCode)
}

func (h *harnessFlagWriter) Write(p []byte) (int, error) {
	h.ensureStamped()
	return h.ResponseWriter.Write(p)
}

func findHarnessFlagWriter(w http.ResponseWriter) *harnessFlagWriter {
	for {
		if hf, ok := w.(*harnessFlagWriter); ok {
			return hf
		}
		un, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = un.Unwrap()
	}
}

func (p *Proxy) productionReview() bool {
	contract, ok := p.Hop.(interface{ ProductionContract() bool })
	return ok && contract.ProductionContract()
}

func mergeHarnessFlags(ctx context.Context, flags []aiuditor.Flag) context.Context {
	if len(flags) == 0 {
		return ctx
	}
	current, _ := ctx.Value(harnessFlagsKey{}).([]aiuditor.Flag)
	return context.WithValue(ctx, harnessFlagsKey{}, aiuditor.MergeFlags(current, flags))
}

func harnessFlagsFrom(ctx context.Context) []aiuditor.Flag {
	flags, _ := ctx.Value(harnessFlagsKey{}).([]aiuditor.Flag)
	return flags
}
func policyCandidate(tier config.Tier) (aiuditor.Candidate, error) {
	provider, locality := tier.PolicyProvider, tier.Locality
	if tier.Gateway {
		provider = "hypermesh"
	}
	if tier.Capabilities != nil {
		if tier.Capabilities.Validate(tier.Model, tier.RuntimeRevision, tier.Provider) != nil {
			return aiuditor.Candidate{}, aiuditor.ErrProductionReview
		}
		measured := "remote"
		if tier.Capabilities.Local {
			measured = "local"
		}
		if locality != "" && locality != measured {
			return aiuditor.Candidate{}, aiuditor.ErrProductionReview
		}
		locality = measured
	}
	if provider == "" || (locality != "local" && locality != "remote") {
		return aiuditor.Candidate{}, aiuditor.ErrProductionReview
	}
	return aiuditor.Candidate{Tier: tier.Name, ModelID: tier.Model, Provider: provider, Locality: locality}, nil
}
func (p *Proxy) review(ctx context.Context, env aiuditor.Envelope, selected config.Tier, candidates []config.Tier, choose bool) (aiuditor.Verdict, context.Context, error) {
	if !p.productionReview() {
		verdict, err := p.Hop.Review(ctx, env)
		return verdict, ctx, err
	}
	var err error
	env.ConversationID, _ = ctx.Value(reviewConversationKey{}).(string)
	ctx, env.RequestID = aiuditor.RequestIDForBody(ctx, env.Request.Body)
	env.Selected, err = policyCandidate(selected)
	if err != nil {
		return aiuditor.Verdict{}, ctx, err
	}
	for _, tier := range candidates {
		candidate, err := policyCandidate(tier)
		if err != nil {
			return aiuditor.Verdict{}, ctx, err
		}
		env.Metadata = append(env.Metadata, candidate)
	}
	verdict, err := p.Hop.Review(ctx, env)
	if err == nil && !choose && env.Event != "upstream_refusal" && verdict.Action != aiuditor.Deny && !slices.Contains(verdict.AllowedModels, selected.Model) {
		verdict.Action = aiuditor.Deny
		verdict.Reason = "selected model excluded by policy"
	}
	if err == nil && len(verdict.Flags) > 0 {
		ctx = mergeHarnessFlags(ctx, verdict.Flags)
	}
	return verdict, ctx, err
}

// Choose before the normal capability, locality, budget, credential and translation
// checks. The final payload is reviewed again and cannot silently switch models.
func (p *Proxy) reviewChoice(r *http.Request, proto string, prepared []byte, stream bool, decision routing.Decision, selected config.Tier) (config.Tier, error) {
	if !p.productionReview() {
		return selected, nil
	}
	flag := r.Header.Get("X-Conductor-Local-Only")
	if (flag != "" && flag != "true" && flag != "false") || (flag == "true" && !localReview(p.Config.AIU)) {
		return config.Tier{}, aiuditor.ErrProductionReview
	}
	candidates := []config.Tier{selected}
	_, captured := r.Context().Value(captureKey{}).(config.Tier)
	retry, _ := r.Context().Value(refusalKey{}).(refusalState)
	_, moneyLimited := spendlimit.From(r.Context())
	if !captured && !moneyLimited && retry.nextTier == "" {
		for _, other := range []config.Tier{p.Config.Cheap, p.Config.Frontier} {
			if other.Configured() && other.Model != selected.Model {
				candidates = append(candidates, other)
			}
		}
	}
	ctx := aiuditor.WithResponseBudget(r.Context(), reserveBody, releaseBody)
	verdict, ctx, err := p.review(ctx, aiuditor.Envelope{
		Request: aiuditor.Request{Protocol: proto, Method: r.Method, Path: r.URL.Path, Stream: stream, Headers: aiuditor.FilterHeaders(r.Header), Body: prepared},
		Routing: aiuditor.Routing{JobClass: decision.JobClass, Tier: selected.Name, ModelID: selected.Model, Reason: decision.Reason},
	}, selected, candidates, true)
	*r = *r.WithContext(ctx)
	defer verdict.Release()
	if err != nil || verdict.Action == aiuditor.Deny {
		return config.Tier{}, aiuditor.ErrProductionReview
	}
	if retry.nextTier == "" && !captured && !moneyLimited {
		optionalReview(r, decision.JobClass, candidates, verdict.AllowedModels)
	}
	for _, candidate := range candidates {
		if !slices.Contains(verdict.AllowedModels, candidate.Model) {
			continue
		}
		if candidate.Model == selected.Model {
			return selected, nil
		}
		if (selected.TaskTokenLimit > 0 && candidate.TaskTokenLimit != selected.TaskTokenLimit) || (selected.TaskOutputLimit > 0 && candidate.TaskOutputLimit != selected.TaskOutputLimit) {
			return config.Tier{}, aiuditor.ErrProductionReview
		}
		candidate.RequiredCapabilities = append(append([]string{}, candidate.RequiredCapabilities...), selected.RequiredCapabilities...)
		if selected.OutputLimit > 0 && (candidate.OutputLimit == 0 || candidate.OutputLimit > selected.OutputLimit) {
			candidate.OutputLimit = selected.OutputLimit
		}
		// Never forward an original endpoint credential to a policy-selected origin.
		if r.Header.Get("X-Conductor-Credential-Origin") == "" {
			origin, err := url.Parse(selected.BaseURL)
			if err != nil {
				return config.Tier{}, aiuditor.ErrProductionReview
			}
			r.Header.Set("X-Conductor-Credential-Origin", origin.Scheme+"://"+origin.Host)
		}
		return candidate, nil
	}
	return config.Tier{}, aiuditor.ErrProductionReview
}
