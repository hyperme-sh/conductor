// Package squadtool implements the owner read behind a negotiated MCP session.
// The host supplies session-bound policy and Plane access, never tool arguments.
package squadtool

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/capabilitydispatch"
)

//go:embed squad-task-status.json
var definition []byte

const Name = "readSquadTaskStatus"

var (
	ErrDenied      = errors.New("squad_task_unavailable")
	ErrInvalid     = errors.New("invalid_request")
	ErrUnavailable = errors.New("unavailable")
)

type Status struct {
	Version int    `json:"version"`
	TaskID  string `json:"task_id"`
	Status  string `json:"status"`
	Desired string `json:"desired"`
}

// Access is scoped to one authenticated owner session. Resolve must recheck
// policy, budget and the source task binding on every invocation. Read calls
// Plane with that binding and maps an authorization refusal to ErrDenied.
type Access interface {
	Discover(context.Context) error
	Resolve(context.Context, uuid.UUID) (BoundRead, error)
	Audit(operation, outcome string)
}

type BoundRead struct {
	Selected aiuditor.Candidate
	TaskID   uuid.UUID
	Routing  aiuditor.Routing
	Read     func(context.Context) ([]byte, error)
}

type Adapter struct {
	Access Access
	Review aiuditor.Hop
}

func (a Adapter) List(ctx context.Context) ([]json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if a.Access == nil || a.Review == nil || ctx.Err() != nil || a.Access.Discover(ctx) != nil || ctx.Err() != nil {
		return nil, ErrDenied
	}
	var spec struct {
		Tool json.RawMessage `json:"tool"`
	}
	if json.Unmarshal(definition, &spec) != nil || len(spec.Tool) == 0 {
		return nil, ErrUnavailable
	}
	return []json.RawMessage{spec.Tool}, nil
}

func (a Adapter) Call(ctx context.Context, name string, args json.RawMessage) (Status, error) {
	if a.Access == nil || a.Review == nil {
		return Status{}, ErrDenied
	}
	outcome := "refused"
	defer func() { a.Access.Audit(Name, outcome) }()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var fields map[string]string
	if name != Name || len(args) > 256 || capabilitydispatch.Decode(args, &fields) != nil || len(fields) != 1 {
		return Status{}, ErrInvalid
	}
	source, err := uuid.Parse(fields["source_task_id"])
	if err != nil || source == uuid.Nil || source.String() != fields["source_task_id"] {
		return Status{}, ErrInvalid
	}
	if ctx.Err() != nil {
		return Status{}, ErrUnavailable
	}
	bound, err := a.Access.Resolve(ctx, source)
	if err != nil || bound.Read == nil || bound.TaskID == uuid.Nil || ctx.Err() != nil {
		return Status{}, ErrDenied
	}
	body, _ := json.Marshal(fields)
	verdict, err := a.Review.Review(ctx, aiuditor.Envelope{
		Selected: bound.Selected, Metadata: []aiuditor.Candidate{bound.Selected}, Routing: bound.Routing, Request: aiuditor.Request{Protocol: "mcp", Method: "tools/call", Path: Name, Body: body},
	})
	defer verdict.Release()
	if err != nil || verdict.Action != aiuditor.Allow || !routeAllowed(bound.Selected, verdict) || ctx.Err() != nil {
		return Status{}, ErrDenied
	}
	raw, err := bound.Read(ctx)
	if errors.Is(err, ErrDenied) {
		return Status{}, ErrDenied
	}
	if err != nil || ctx.Err() != nil || len(raw) > 4096 {
		return Status{}, ErrUnavailable
	}
	// Struct decoding alone accepts case-insensitive aliases.
	var keys map[string]json.RawMessage
	if capabilitydispatch.Decode(raw, &keys) != nil || len(keys) != 4 ||
		keys["version"] == nil || keys["task_id"] == nil || keys["status"] == nil || keys["desired"] == nil {
		return Status{}, ErrUnavailable
	}
	var result Status
	if json.Unmarshal(raw, &result) != nil || result.Version != 1 || result.TaskID != bound.TaskID.String() ||
		!slices.Contains([]string{"queued", "delivered", "completed", "cancelled", "failed", "unknown"}, result.Status) ||
		!slices.Contains([]string{"running", "paused", "stopped"}, result.Desired) {
		return Status{}, ErrUnavailable
	}
	outcome = "success"
	return result, nil
}

func routeAllowed(selected aiuditor.Candidate, v aiuditor.Verdict) bool {
	if selected.ModelID == "" {
		return v.Route == nil && len(v.AllowedModels) == 0
	}
	return v.Route != nil && len(v.AllowedModels) == 1 && v.AllowedModels[0] == selected.ModelID
}
