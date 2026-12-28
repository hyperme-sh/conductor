//go:build !linux

package cli

import (
	"fmt"
	"io"
)

func squadMCP(_ []string, stderr io.Writer) int {
	fmt.Fprintln(stderr, "squad-mcp requires a private Linux grant pipe")
	return 2
}
