package squadtool

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNegotiatedSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f := &fixture{action: aiuditor.Allow, reply: output}
	server, client := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- (Adapter{f, f}).Serve(ctx, server) }()
	c := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	session, err := c.Connect(ctx, client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	init := session.InitializeResult()
	if init.ProtocolVersion == "" || init.Capabilities.Tools == nil {
		t.Fatal("missing negotiation")
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != Name {
		t.Fatal(err)
	}
	params := &mcp.CallToolParams{Name: Name, Arguments: map[string]string{"source_task_id": sourceID}}
	result, err := session.CallTool(ctx, params)
	if err != nil || result.IsError || result.StructuredContent == nil {
		t.Fatal(err)
	}
	bad, err := session.CallTool(ctx, &mcp.CallToolParams{Name: Name, Arguments: map[string]string{"action": "pause"}})
	if err != nil || !bad.IsError {
		t.Fatal("accepted control")
	}
	session.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("session did not exit")
	}
	if f.reads != 1 {
		t.Fatal("unexpected read count")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestPlaneSession(t *testing.T) {
	id := uuid.MustParse(sourceID)
	g := Grant{Origin: "https://plane.invalid", Bearer: "fixture", Tenant: id, Bot: id, Task: id, Expires: time.Now().Add(time.Minute), Reads: 1,
		Selected: aiuditor.Candidate{ModelID: "selected", Tier: "cheap"}, Scope: Scope{Version: 1, Source: id, Assignment: id, Session: id, Forum: "fixture", Delegation: "bound"}}
	raw, _ := json.Marshal(g)
	if _, err := NewOwner(bytes.NewReader(raw), "other", io.Discard); err != ErrDenied {
		t.Fatal("tenant mismatch")
	}
	access, err := NewOwner(bytes.NewReader(raw), sourceID, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	o := access.(*owner)
	calls := 0
	o.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(req.Body)
		expected, _ := json.Marshal(g.Scope)
		if req.Method != "POST" || req.URL.String() != g.Origin+"/api/v1/hypermesh/bots/"+sourceID+"/forum/task-status" || req.Header.Get("Authorization") != "Bearer fixture" || req.Header.Get("X-Tenant-ID") != sourceID || !bytes.Equal(body, expected) {
			t.Fatal("incorrect Plane request")
		}
		return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("private"))}, nil
	})
	ctx := context.Background()
	if _, err = o.Resolve(ctx, uuid.Nil); err != ErrDenied {
		t.Fatal("accepted wrong source")
	}
	b, err := o.Resolve(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Read(ctx); err != ErrDenied || calls != 1 {
		t.Fatal("Plane refusal lost")
	}
	if _, err = o.Resolve(ctx, id); err != ErrDenied || o.Discover(ctx) != ErrDenied {
		t.Fatal("budget exceeded")
	}
	v := aiuditor.Verdict{Route: &aiuditor.RouteConstraint{}, AllowedModels: []string{"selected"}}
	if !routeAllowed(g.Selected, v) {
		t.Fatal("selected route lost")
	}
	v.AllowedModels = []string{"other"}
	if routeAllowed(g.Selected, v) {
		t.Fatal("changed route")
	}
}

// Only the CI contract driver starts this synthetic stdio peer. Never
// include a fixture mode in the shipped command.
func TestStdioPeer(t *testing.T) {
	if os.Getenv("SQUAD_STDIO_FIXTURE") != "1" {
		t.Skip("standalone contract peer")
	}
	f := &fixture{action: aiuditor.Allow, reply: output}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := (Adapter{f, f}).Serve(ctx, &mcp.StdioTransport{})
	cancel()
	// Keep the test runner's summary off the JSON-RPC stream.
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}
