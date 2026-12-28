package squadtool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/capabilitydispatch"
)

// Grant is passed privately by the trusted launcher. Plane revalidates the
// active account link, assignment and delegation on each authorized read.
type Grant struct {
	Origin   string             `json:"origin"`
	Bearer   string             `json:"bearer"`
	Tenant   uuid.UUID          `json:"tenant_id"`
	Bot      uuid.UUID          `json:"bot_id"`
	Task     uuid.UUID          `json:"task_id"`
	Scope    Scope              `json:"request"`
	Selected aiuditor.Candidate `json:"selected"`
	Expires  time.Time          `json:"expires"`
	Reads    int32              `json:"reads"`
}

type Scope struct {
	Version    int       `json:"version"`
	Forum      string    `json:"forum_id"`
	Delegation string    `json:"delegation_id"`
	Source     uuid.UUID `json:"source_task_id"`
	Assignment uuid.UUID `json:"assignment_id"`
	Session    uuid.UUID `json:"session_id"`
}

type owner struct {
	grant     Grant
	remaining atomic.Int32
	client    http.Client
	audit     io.Writer
}

func NewOwner(input io.Reader, tenant string, audit io.Writer) (Access, error) {
	raw, err := io.ReadAll(io.LimitReader(input, 16385))
	var g Grant
	if err != nil || len(raw) > 16384 || capabilitydispatch.Decode(raw, &g) != nil || audit == nil {
		return nil, ErrDenied
	}
	u, err := url.Parse(g.Origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || g.Origin != "https://"+u.Host || g.Bearer == "" || g.Tenant.String() != tenant || g.Reads < 1 || !time.Now().Before(g.Expires) {
		return nil, ErrDenied
	}
	s := g.Scope
	if s.Version != 1 || s.Forum == "" || s.Delegation == "" || g.Selected.ModelID == "" || g.Selected.Tier == "" {
		return nil, ErrDenied
	}
	for _, id := range []uuid.UUID{g.Tenant, g.Bot, g.Task, s.Source, s.Assignment, s.Session} {
		if id == uuid.Nil {
			return nil, ErrDenied
		}
	}
	o := &owner{grant: g, audit: audit, client: http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	o.remaining.Store(g.Reads)
	return o, nil
}

func (o *owner) Audit(op, outcome string) { fmt.Fprintln(o.audit, op, outcome) }
func (o *owner) Discover(ctx context.Context) error {
	if ctx.Err() != nil || !time.Now().Before(o.grant.Expires) || o.remaining.Load() <= 0 {
		return ErrDenied
	}
	return nil
}

func (o *owner) Resolve(ctx context.Context, source uuid.UUID) (BoundRead, error) {
	g := o.grant
	if source != g.Scope.Source || o.Discover(ctx) != nil || o.remaining.Add(-1) < 0 {
		return BoundRead{}, ErrDenied
	}
	return BoundRead{TaskID: g.Task, Selected: g.Selected, Routing: aiuditor.Routing{ModelID: g.Selected.ModelID, Tier: g.Selected.Tier, JobClass: Name}, Read: o.read}, nil
}

func (o *owner) read(ctx context.Context) ([]byte, error) {
	g := o.grant
	ctx, cancel := context.WithDeadline(ctx, g.Expires)
	defer cancel()
	body, _ := json.Marshal(g.Scope)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.Origin+"/api/v1/hypermesh/bots/"+g.Bot.String()+"/forum/task-status", bytes.NewReader(body))
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.Bearer)
	req.Header.Set("X-Tenant-ID", g.Tenant.String())
	res, err := o.client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrDenied
	case http.StatusOK:
		return io.ReadAll(io.LimitReader(res.Body, 4097))
	default:
		return nil, ErrUnavailable
	}
}
