package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
	"github.com/hyperme-sh/hypermesh-conductor/internal/squadtool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func squadMCP(args []string, stderr io.Writer) int {
	if len(args) != 1 || runtime.GOOS != "linux" {
		fmt.Fprintln(stderr, "usage: conductor squad-mcp CONFIG (Linux, private grant pipe at fd 3)")
		return 2
	}
	cfg, err := config.Load(args[0])
	if err != nil || cfg.AIU.Mode != config.AIUModeHTTP {
		return 1
	}
	hop, err := hopFrom(cfg)
	if err != nil {
		return 1
	}
	pipe := os.NewFile(3, "owner-grant")
	if pipe == nil {
		return 1
	}
	info, err := pipe.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		pipe.Close()
		return 1
	}
	timer := time.AfterFunc(10*time.Second, func() { pipe.Close() })
	access, err := squadtool.NewOwner(pipe, os.Getenv(aiuditor.ServiceTenantEnv), stderr)
	timer.Stop()
	pipe.Close()
	if err != nil {
		return 1
	}
	adapter := squadtool.Adapter{Access: access, Review: hop}
	if adapter.Serve(context.Background(), &mcp.StdioTransport{}) != nil {
		return 1
	}
	return 0
}
