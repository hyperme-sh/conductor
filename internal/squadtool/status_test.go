package squadtool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
)

const sourceID = "00000000-0000-4000-8000-000000000001"
const input = `{"source_task_id":"` + sourceID + `"}`
const output = `{"version":1,"task_id":"00000000-0000-8000-8000-000000000004","status":"queued","desired":"running"}`

type fixture struct {
	action, reply, audit string
	reads, resolves      int
	revoked              bool
	failure              error
}

func (f *fixture) Audit(op, outcome string) { f.audit = op + "/" + outcome }
func (f *fixture) Discover(context.Context) error {
	if f.revoked {
		return ErrDenied
	}
	return nil
}
func (f *fixture) Resolve(_ context.Context, id uuid.UUID) (BoundRead, error) {
	f.resolves++
	if f.revoked || id.String() != sourceID {
		return BoundRead{}, ErrDenied
	}
	return BoundRead{TaskID: uuid.MustParse("00000000-0000-8000-8000-000000000004"),
		Routing: aiuditor.Routing{Tier: "fixture"},
		Read:    func(context.Context) ([]byte, error) { f.reads++; return []byte(f.reply), f.failure }}, nil
}
func (f *fixture) Review(_ context.Context, env aiuditor.Envelope) (aiuditor.Verdict, error) {
	if env.Request.Path != Name || string(env.Request.Body) != input || env.Routing.Tier != "fixture" {
		return aiuditor.Verdict{}, ErrDenied
	}
	return aiuditor.Verdict{Action: f.action}, nil
}

func TestOwnerRead(t *testing.T) {
	f := &fixture{action: aiuditor.Allow, reply: output}
	a := Adapter{f, f}
	ctx := context.Background()
	list, err := a.List(ctx)
	var tool struct {
		Name        string
		InputSchema struct{ Properties map[string]any }
	}
	if err != nil || len(list) != 1 || json.Unmarshal(list[0], &tool) != nil || tool.Name != Name || len(tool.InputSchema.Properties) != 1 || tool.InputSchema.Properties["source_task_id"] == nil {
		t.Fatal("unexpected discovery")
	}
	status, err := a.Call(ctx, Name, []byte(input))
	if err != nil || status.Status != "queued" || f.audit != Name+"/success" {
		t.Fatal(status, err)
	}
	f.revoked = true
	if _, err = a.List(ctx); err != ErrDenied {
		t.Fatal(err)
	}
	if _, err = a.Call(ctx, Name, []byte(input)); err != ErrDenied || f.reads != 1 || f.resolves != 2 || f.audit != Name+"/refused" {
		t.Fatal("stale authorization")
	}
}

func TestNoControlOrAuthorityOverride(t *testing.T) {
	f := &fixture{action: aiuditor.Allow}
	a := Adapter{f, f}
	for _, raw := range []string{`{}`, `null`, input + "{}", input[:len(input)-1] + `,"action":"pause"}`, input[:len(input)-1] + `,"source_task_id":"` + sourceID + `"}`, `{"principal":"owner"}`} {
		if _, err := a.Call(context.Background(), Name, []byte(raw)); err != ErrInvalid {
			t.Fatal(err)
		}
	}
	if f.resolves != 0 {
		t.Fatal("invalid input reached policy")
	}
}

func TestNoReplayOrFallback(t *testing.T) {
	for _, action := range []string{aiuditor.Deny, aiuditor.Modify, ""} {
		f := &fixture{action: action}
		if _, err := (Adapter{f, f}).Call(context.Background(), Name, []byte(input)); err != ErrDenied || f.reads != 0 {
			t.Fatal("review bypass")
		}
	}
	for _, f := range []*fixture{
		{action: aiuditor.Allow, reply: strings.Replace(output, "task_id", "Task_ID", 1)},
		{action: aiuditor.Allow, reply: output[:len(output)-1] + `,"STATUS":"completed"}`},
		{action: aiuditor.Allow, reply: output[:len(output)-1] + `,"payload":"extra"}`},
		{action: aiuditor.Allow, reply: `{"version":1,"task_id":"other","status":"queued","desired":"running"}`},
		{action: aiuditor.Allow, failure: errors.New("private upstream message")},
		{action: aiuditor.Allow, failure: context.DeadlineExceeded},
	} {
		if _, err := (Adapter{f, f}).Call(context.Background(), Name, []byte(input)); err != ErrUnavailable || f.reads != 1 {
			t.Fatal("expected one failed read")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fixture{action: aiuditor.Allow}
	if _, err := (Adapter{f, f}).Call(ctx, Name, []byte(input)); err != ErrUnavailable || f.resolves != 0 {
		t.Fatal("cancelled call dispatched")
	}
}
