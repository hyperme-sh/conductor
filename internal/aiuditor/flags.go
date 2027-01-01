package aiuditor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	maxFlagCategoryChars    = 128
	maxFlagExplanationChars = 512
	maxTicketIDChars        = 128
)

// Flag is a harness-visible content-review signal. It carries no prompt text.
type Flag struct {
	FlagID      string `json:"flag_id"`
	Category    string `json:"category"`
	RuleID      string `json:"rule_id,omitempty"`
	Severity    string `json:"severity"`
	Explanation string `json:"explanation"`
}

func flagDedupKey(flag Flag) string {
	return strings.TrimSpace(flag.Category) + "\x00" + strings.TrimSpace(flag.RuleID)
}

// dedupeFlagsByCategoryRule keeps the first flag for each category+rule_id in one verdict.
func dedupeFlagsByCategoryRule(flags []Flag) []Flag {
	if len(flags) < 2 {
		return flags
	}
	seen := map[string]struct{}{}
	out := make([]Flag, 0, len(flags))
	for _, flag := range flags {
		key := flagDedupKey(flag)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, flag)
	}
	return out
}

// MergeFlags returns existing flags plus added ones, deduplicated by flag_id and category+rule_id.
func MergeFlags(existing, added []Flag) []Flag {
	if len(added) == 0 {
		return existing
	}
	seenID := map[string]struct{}{}
	seenKey := map[string]struct{}{}
	out := make([]Flag, 0, len(existing)+len(added))
	appendUnique := func(flag Flag) {
		if _, ok := seenID[flag.FlagID]; ok {
			return
		}
		key := flagDedupKey(flag)
		if _, ok := seenKey[key]; ok {
			return
		}
		seenID[flag.FlagID] = struct{}{}
		seenKey[key] = struct{}{}
		out = append(out, flag)
	}
	for _, flag := range existing {
		appendUnique(flag)
	}
	for _, flag := range added {
		appendUnique(flag)
	}
	return out
}

var enterpriseOutcomes = map[string]struct{}{
	"permitted_by_role":     {},
	"allowed_by_ticket":     {},
	"jit_approval_required": {},
	"blocked_by_policy":     {},
}

func validateEnterpriseVerdict(verdict Verdict) error {
	if verdict.EnterpriseOutcome != "" {
		if _, ok := enterpriseOutcomes[verdict.EnterpriseOutcome]; !ok {
			return fmt.Errorf("aiuditor enterprise_outcome is invalid")
		}
	}
	if ticket := strings.TrimSpace(verdict.TicketID); verdict.TicketID != "" {
		if ticket == "" || utf8.RuneCountInString(ticket) > maxTicketIDChars {
			return fmt.Errorf("aiuditor ticket_id is invalid")
		}
	}
	return nil
}

func validateFlags(flags []Flag) error {
	seen := map[string]struct{}{}
	for _, flag := range flags {
		if err := uuid.Validate(flag.FlagID); err != nil {
			return fmt.Errorf("aiuditor flag_id is not a UUID")
		}
		if _, dup := seen[flag.FlagID]; dup {
			return fmt.Errorf("aiuditor flags repeat flag_id")
		}
		seen[flag.FlagID] = struct{}{}
		category := strings.TrimSpace(flag.Category)
		if category == "" || utf8.RuneCountInString(category) > maxFlagCategoryChars {
			return fmt.Errorf("aiuditor flag category is invalid")
		}
		switch flag.Severity {
		case "low", "medium", "high":
		default:
			return fmt.Errorf("aiuditor flag severity is invalid")
		}
		explanation := strings.TrimSpace(flag.Explanation)
		if explanation == "" || utf8.RuneCountInString(explanation) > maxFlagExplanationChars {
			return fmt.Errorf("aiuditor flag explanation is invalid")
		}
	}
	return nil
}

type bodyReviewKey struct{}
type auxiliaryBodyReviewKey struct{}

type bodyReviewState struct {
	requestID string
	digest    string
}

// WithBodyReviewCorrelation starts a per-request correlation scope for content review.
func WithBodyReviewCorrelation(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Value(bodyReviewKey{}).(*bodyReviewState); ok {
		return ctx
	}
	return context.WithValue(ctx, bodyReviewKey{}, &bodyReviewState{requestID: uuid.NewString()})
}

// WithAuxiliaryBodyReviewCorrelation isolates summarize/OCR review ids from the parent inference body.
func WithAuxiliaryBodyReviewCorrelation(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Value(auxiliaryBodyReviewKey{}).(*bodyReviewState); ok {
		return ctx
	}
	return context.WithValue(ctx, auxiliaryBodyReviewKey{}, &bodyReviewState{requestID: uuid.NewString()})
}

func bodyReviewStateFor(ctx context.Context) (*bodyReviewState, bool) {
	if state, ok := ctx.Value(auxiliaryBodyReviewKey{}).(*bodyReviewState); ok {
		return state, true
	}
	if state, ok := ctx.Value(bodyReviewKey{}).(*bodyReviewState); ok {
		return state, true
	}
	return nil, false
}

// RequestIDForBody returns Conductor's request_id for this body generation (logging and correlation).
// AIuditor content-review replay uses its own cache key from tenant, user, protocol, body, locality, and versions.
func RequestIDForBody(ctx context.Context, body []byte) (context.Context, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	state, ok := bodyReviewStateFor(ctx)
	if !ok {
		ctx = WithBodyReviewCorrelation(ctx)
		state = ctx.Value(bodyReviewKey{}).(*bodyReviewState)
	}
	digest := digestBody(body)
	if state.digest != "" && state.digest != digest {
		state.requestID = uuid.NewString()
	}
	state.digest = digest
	return ctx, state.requestID
}

func digestBody(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Malformed optional metadata cannot change a policy decision.
func decodeConsultSummary(raw json.RawMessage) *ConsultSummary {
	var summary ConsultSummary
	if len(raw) == 0 || json.Unmarshal(raw, &summary) != nil || strings.TrimSpace(summary.Text) == "" {
		return nil
	}
	switch summary.Result {
	case "clear", "flag", "block", "incomplete":
		return &summary
	}
	return nil
}

// DecodeProductionVerdict decodes a production verdict, validates known fields, and ignores unknown JSON fields.
func DecodeProductionVerdict(body []byte) (Verdict, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	var wire struct {
		Verdict
		Summary json.RawMessage `json:"consult_summary"`
	}
	if err := dec.Decode(&wire); err != nil {
		return Verdict{}, fmt.Errorf("aiuditor response was not JSON")
	}
	verdict := wire.Verdict
	verdict.ConsultSummary = decodeConsultSummary(wire.Summary)
	if err := validateFlags(verdict.Flags); err != nil {
		return Verdict{}, err
	}
	verdict.Flags = dedupeFlagsByCategoryRule(verdict.Flags)
	if err := validateEnterpriseVerdict(verdict); err != nil {
		return Verdict{}, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return Verdict{}, fmt.Errorf("aiuditor response has trailing content")
	}
	return verdict, nil
}
