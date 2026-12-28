package squadtool

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Serve owns one host-bound session. The transport handles initialization,
// cancellation and shutdown. Never share an Adapter across owners.
func (a Adapter) Serve(ctx context.Context, transport mcp.Transport) error {
	var spec struct {
		Tool *mcp.Tool `json:"tool"`
	}
	if a.Access == nil || a.Review == nil || json.Unmarshal(definition, &spec) != nil || spec.Tool == nil || spec.Tool.Name != Name {
		return ErrUnavailable
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "hypermesh-conductor", Version: "1"}, nil)
	s.AddTool(spec.Tool, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		status, err := a.Call(ctx, r.Params.Name, r.Params.Arguments)
		if err != nil {
			code := ErrUnavailable
			if errors.Is(err, ErrDenied) || errors.Is(err, ErrInvalid) {
				code = err
			}
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: code.Error()}}}, nil
		}
		raw, _ := json.Marshal(status)
		return &mcp.CallToolResult{StructuredContent: status, Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
	})
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/list" {
				if _, err := a.List(ctx); err != nil {
					return &mcp.ListToolsResult{Tools: []*mcp.Tool{}}, nil
				}
			}
			return next(ctx, method, req)
		}
	})
	return s.Run(ctx, transport)
}
