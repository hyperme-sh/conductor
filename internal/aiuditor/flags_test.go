package aiuditor

import (
	"context"
	"strings"
	"testing"
)

func TestDecodeProductionVerdictAcceptsFlagsAndRejectsUnknownFields(t *testing.T) {
	flagID := "11111111-1111-4111-8111-111111111111"
	body := []byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"flags":[{"flag_id":"` + flagID + `","category":"destructive_action","severity":"medium","explanation":"may delete data"}]}`)
	verdict, err := DecodeProductionVerdict(body)
	if err != nil || len(verdict.Flags) != 1 || verdict.Flags[0].Category != "destructive_action" {
		t.Fatal("flags not accepted", err, verdict)
	}
	legacy := []byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]}}`)
	if _, err := DecodeProductionVerdict(legacy); err != nil {
		t.Fatal("legacy verdict rejected", err)
	}
	if _, err := DecodeProductionVerdict([]byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"extra":true}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestAuxiliaryReviewDoesNotMutateParentBodyCorrelation(t *testing.T) {
	parent := WithBodyReviewCorrelation(context.Background())
	mainBody := []byte(`{"messages":[]}`)
	parent, mainID := RequestIDForBody(parent, mainBody)
	aux := WithAuxiliaryBodyReviewCorrelation(parent)
	summary := []byte(`{"model":"m","messages":[]}`)
	aux, summaryID := RequestIDForBody(aux, summary)
	parent, mainAgain := RequestIDForBody(parent, mainBody)
	if mainID != mainAgain || summaryID == "" || mainID == summaryID {
		t.Fatal("parent correlation changed", mainID, mainAgain, summaryID)
	}
	_, _ = aux, summary
}

func TestRequestIDForBodyStableUntilBodyChanges(t *testing.T) {
	ctx := WithBodyReviewCorrelation(context.Background())
	body := []byte(`{"messages":[]}`)
	ctx, first := RequestIDForBody(ctx, body)
	ctx, second := RequestIDForBody(ctx, body)
	if first == "" || first != second {
		t.Fatal("expected stable request id", first, second)
	}
	ctx, third := RequestIDForBody(ctx, []byte(`{"messages":[{"role":"user","content":"x"}]}`))
	if third == first {
		t.Fatal("expected new request id after body change")
	}
}

func TestMergeFlagsDedupesByID(t *testing.T) {
	a := Flag{FlagID: "11111111-1111-4111-8111-111111111111", Category: "a", Severity: "low", Explanation: "one"}
	b := Flag{FlagID: "22222222-2222-4222-8222-222222222222", Category: "b", Severity: "high", Explanation: "two"}
	merged := MergeFlags([]Flag{a}, []Flag{a, b})
	if len(merged) != 2 || merged[1].Category != "b" {
		t.Fatal("merge failed", merged)
	}
}

func TestDecodeProductionVerdictAcceptsEnterpriseFields(t *testing.T) {
	flagID := "11111111-1111-4111-8111-111111111111"
	withEnterprise := []byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"flags":[{"flag_id":"` + flagID + `","category":"destructive_action","severity":"medium","explanation":"may change data"}],"enterprise_outcome":"allowed_by_ticket","ticket_id":"CHG-42"}`)
	verdict, err := DecodeProductionVerdict(withEnterprise)
	if err != nil || verdict.EnterpriseOutcome != "allowed_by_ticket" || verdict.TicketID != "CHG-42" {
		t.Fatal("enterprise verdict not accepted", err, verdict)
	}
	legacy := []byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]}}`)
	if _, err := DecodeProductionVerdict(legacy); err != nil {
		t.Fatal("verdict without enterprise fields rejected", err)
	}
	if _, err := DecodeProductionVerdict([]byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"enterprise_outcome":"unknown"}`)); err == nil {
		t.Fatal("invalid enterprise_outcome accepted")
	}
}

func TestValidateFlagsRejectsInvalidSeverity(t *testing.T) {
	err := validateFlags([]Flag{{FlagID: "11111111-1111-4111-8111-111111111111", Category: "x", Severity: "critical", Explanation: strings.Repeat("e", 4)}})
	if err == nil {
		t.Fatal("invalid severity accepted")
	}
}

func TestValidateFlagsCategoryLengthUsesCharactersNotBytes(t *testing.T) {
	longRunes := strings.Repeat("é", maxFlagCategoryChars+1)
	err := validateFlags([]Flag{{FlagID: "11111111-1111-4111-8111-111111111111", Category: longRunes, Severity: "low", Explanation: "ok"}})
	if err == nil {
		t.Fatal("expected category char limit")
	}
	okCategory := strings.Repeat("€", maxFlagCategoryChars)
	if err := validateFlags([]Flag{{FlagID: "11111111-1111-4111-8111-111111111111", Category: okCategory, Severity: "low", Explanation: strings.Repeat("x", maxFlagExplanationChars)}}); err != nil {
		t.Fatal("expected unicode within limits", err)
	}
}

func TestValidReviewHTTPTimeout(t *testing.T) {
	if ValidReviewHTTPTimeout(DefaultModelReviewDeadline) || !ValidReviewHTTPTimeout(DefaultReviewHTTPTimeout) {
		t.Fatal("timeout must be strictly above AIuditor deadline")
	}
}