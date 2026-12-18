package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/hyperme-sh/hypermesh-conductor/internal/capabilitydispatch"
	"github.com/hyperme-sh/hypermesh-conductor/internal/machineingress"
)

func workerGrantCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("worker-grant", flag.ContinueOnError)
	fs.SetOutput(stderr)
	plane := fs.String("plane", "", "trusted Plane origin")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return 2
	}
	var input struct {
		Credential string                            `json:"credential"`
		Request    machineingress.WorkerGrantRequest `json:"request"`
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 8193))
	if err != nil || len(raw) > 8192 || capabilitydispatch.Decode(raw, &input) != nil {
		fmt.Fprintln(stderr, "Worker grant unavailable")
		return 1
	}
	client := machineingress.Client{Origin: *plane}
	view, err := client.ReadWorkerGrant(context.Background(), input.Credential, input.Request)
	if err != nil {
		fmt.Fprintln(stderr, "Worker grant unavailable")
		return 1
	}
	return writePretty(stdout, view)
}

func workerRunCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("worker-run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	plane := fs.String("plane", "", "trusted Plane origin")
	socket := fs.String("broker-socket", "", "private worker broker socket")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *socket == "" {
		return 2
	}
	var input struct {
		Credential string                   `json:"credential"`
		Run        machineingress.WorkerRun `json:"run"`
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 8193))
	if err != nil || len(raw) > 8192 || capabilitydispatch.Decode(raw, &input) != nil {
		return 1
	}
	progress, err := (machineingress.Client{Origin: *plane}).RunWorker(context.Background(), input.Credential, *socket, input.Run)
	if err != nil {
		if progress.Checkpoint != "" {
			_ = writePretty(stdout, progress)
		}
		fmt.Fprintln(stderr, "Worker stopped. Reconcile the same delivery before proceeding.")
		return 1
	}
	return writePretty(stdout, progress)
}
