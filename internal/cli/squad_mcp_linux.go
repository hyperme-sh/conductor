package cli

import (
	"context"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"time"

	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
	"github.com/hyperme-sh/hypermesh-conductor/internal/squadtool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func squadMCP(args []string, stderr io.Writer) int {
	if len(args) != 1 {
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
	pipe, err := grantPipe(3, time.Now().Add(10*time.Second))
	if err != nil {
		return 1
	}
	access, err := squadtool.NewOwner(pipe, os.Getenv(aiuditor.ServiceTenantEnv), stderr)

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

// grantPipe takes ownership of the inherited descriptor. Go checks O_NONBLOCK
// when wrapping an fd to decide whether to register it with the poller.
func grantPipe(fd int, deadline time.Time) (*os.File, error) {
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFIFO || unix.SetNonblock(fd, true) != nil {
		unix.Close(fd)
		return nil, squadtool.ErrDenied
	}
	pipe := os.NewFile(uintptr(fd), "owner-grant")
	if pipe == nil {
		unix.Close(fd)
		return nil, squadtool.ErrDenied
	}
	if err := pipe.SetReadDeadline(deadline); err != nil {
		pipe.Close()
		return nil, err
	}
	return pipe, nil
}
