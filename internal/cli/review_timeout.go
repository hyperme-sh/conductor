package cli

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
)

// Audit every supplied file with the runtime parser. Never echo config errors
// because they may include provider URLs or other private fields.
func auditReviewTimeout(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("audit-review-timeout", flag.ContinueOnError)
	flags.SetOutput(stderr)
	seconds := flags.Float64("service-seconds", aiuditor.DefaultReviewHTTPTimeout.Seconds(), "AIUDITOR_CONDUCTOR_REVIEW_TIMEOUT_SECONDS")
	if flags.Parse(args) != nil || flags.NArg() == 0 || !(*seconds >= aiuditor.DefaultReviewHTTPTimeout.Seconds() && *seconds <= 30) {
		fmt.Fprintln(stderr, "usage: conductor audit-review-timeout [-service-seconds N (10 <= N <= 30)] FILE...")
		return 2
	}
	expected := time.Duration(*seconds * float64(time.Second))
	failed := 0
	for i, path := range flags.Args() {
		cfg, err := config.Load(path)
		if err != nil {
			fmt.Fprintf(stderr, "file %d: cannot load endpoint configuration, check file access, schema and aiuditor.timeout_seconds (>=10)\n", i+1)
			failed = 1
			continue
		}
		if cfg.AIU.Timeout != expected {
			fmt.Fprintf(stderr, "file %d: aiuditor.timeout_seconds=%g, expected %g\n", i+1, cfg.AIU.Timeout.Seconds(), expected.Seconds())
			failed = 1
			continue
		}
		fmt.Fprintf(stdout, "file %d: mode=%s aiuditor.timeout_seconds=%g\n", i+1, cfg.AIU.Mode, expected.Seconds())
	}
	return failed
}
