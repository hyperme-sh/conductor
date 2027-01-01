package aiuditor

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDecodeProductionVerdictAcceptsFlagsAndIgnoresUnknownFields(t *testing.T) {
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
	withExtra := []byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"future_field":"v1"}`)
	if _, err := DecodeProductionVerdict(withExtra); err != nil {
		t.Fatal("unknown verdict field should be ignored", err)
	}
	if _, err := DecodeProductionVerdict([]byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"flags":[{"flag_id":"` + flagID + `","category":"x","severity":"critical","explanation":"bad"}]}`)); err == nil {
		t.Fatal("malformed known flag field should fail")
	}
}

func TestDecodeProductionVerdictDedupesFlagsByCategoryRule(t *testing.T) {
	body := []byte(`{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"m"}]},"flags":[
		{"flag_id":"11111111-1111-4111-8111-111111111111","category":"destructive_action","rule_id":"destructive.bulk","severity":"medium","explanation":"one"},
		{"flag_id":"22222222-2222-4222-8222-222222222222","category":"destructive_action","rule_id":"destructive.bulk","severity":"high","explanation":"two"}
	]}`)
	verdict, err := DecodeProductionVerdict(body)
	if err != nil || len(verdict.Flags) != 1 || verdict.Flags[0].Explanation != "one" {
		t.Fatal("duplicate category+rule not deduped", err, verdict.Flags)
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

func TestMergeFlagsDedupesCategoryRuleAcrossReviews(t *testing.T) {
	first := Flag{FlagID: "11111111-1111-4111-8111-111111111111", Category: "destructive_action", Severity: "medium", Explanation: "first"}
	second := Flag{FlagID: "22222222-2222-4222-8222-222222222222", Category: "destructive_action", Severity: "high", Explanation: "second"}
	merged := MergeFlags([]Flag{first}, []Flag{second})
	if len(merged) != 1 || merged[0].Explanation != "first" {
		t.Fatal("expected one harness flag per category when rule_id absent", merged)
	}
	otherRule := Flag{FlagID: "33333333-3333-4333-8333-333333333333", Category: "destructive_action", RuleID: "heuristic.pack", Severity: "medium", Explanation: "third"}
	merged = MergeFlags([]Flag{first}, []Flag{otherRule})
	if len(merged) != 2 {
		t.Fatal("different rule_id under same category should both remain", merged)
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
	if ValidReviewHTTPTimeout(10*time.Second-time.Nanosecond) || DefaultReviewHTTPTimeout != 10*time.Second || !ValidReviewHTTPTimeout(DefaultReviewHTTPTimeout) {
		t.Fatal("configured timeout must be at least 10s")
	}
}

func TestDecodeProductionConsultSummary(t *testing.T) {
	for _, result := range []string{"clear", "flag", "block", "incomplete"} {
		body := `{"action":"allow","consult_summary":{"result":"` + result + `","text":"  service wording  "}}`
		v, err := DecodeProductionVerdict([]byte(body))
		if err != nil || v.Action != "allow" || v.ConsultSummary == nil || v.ConsultSummary.Result != result || v.ConsultSummary.Text != "  service wording  " {
			t.Fatalf("lost supplied summary for %s or changed verdict: %v", result, err)
		}
	}
	for _, optional := range []string{"", `,"consult_summary":null`, `,"consult_summary":1`, `,"consult_summary":{"result":"flag"}`, `,"consult_summary":{"text":"x","result":"other"}`, `,"consult_summary":{"result":"clear","text":42}`} {
		v, err := DecodeProductionVerdict([]byte(`{"action":"deny"` + optional + `}`))
		if err != nil || v.Action != "deny" || v.ConsultSummary != nil {
			t.Fatalf("optional metadata affected deny: %v", err)
		}
		if _, err := DecodeProductionVerdict([]byte(`{"action":"allow","enterprise_outcome":"invalid"` + optional + `}`)); err == nil {
			t.Fatal("accepted invalid verdict")
		}
	}
}
