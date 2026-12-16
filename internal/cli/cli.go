// Package cli implements the agentready command line.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/lazy-ants/agent-ready-store/internal/audit"
	"github.com/lazy-ants/agent-ready-store/internal/fetch"
	"github.com/lazy-ants/agent-ready-store/internal/report"
)

// Exit codes.
const (
	ExitOK             = 0 // every audit succeeded and met --fail-under
	ExitBelowThreshold = 1 // at least one score is below --fail-under
	ExitError          = 2 // bad usage, or at least one store could not be audited
)

// Env carries what main injects.
type Env struct {
	Version string
	// ConfigureFetch lets tests adjust the HTTP client options.
	ConfigureFetch func(*fetch.Options)
}

type config struct {
	json, markdown, verbose, showVersion bool
	failUnder                            int
	timeout                              time.Duration
	maxBodyKiB                           int64
	allowPrivate                         bool
	userAgent                            string
	concurrency                          int
	targets                              []string
}

func newFlagSet(c *config, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("agentready", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&c.json, "json", false, "print results as JSON")
	fs.BoolVar(&c.markdown, "markdown", false, "print results as Markdown (for pull request comments)")
	fs.BoolVar(&c.verbose, "verbose", false, "show the notes of every check")
	fs.BoolVar(&c.verbose, "v", false, "shorthand for -verbose")
	fs.IntVar(&c.failUnder, "fail-under", 0, "exit with status 1 when a score is below `N` (1-100); 0 disables the gate")
	fs.DurationVar(&c.timeout, "timeout", 10*time.Second, "timeout of each HTTP request")
	fs.Int64Var(&c.maxBodyKiB, "max-body", 2048, "largest response body to read, in `KiB`")
	fs.BoolVar(&c.allowPrivate, "allow-private", false, "allow loopback and private network targets (off by default)")
	fs.StringVar(&c.userAgent, "user-agent", "", "User-Agent header to send (default identifies agentready)")
	fs.IntVar(&c.concurrency, "concurrency", 2, "number of stores audited at the same time (1-8)")
	fs.BoolVar(&c.showVersion, "version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: agentready [flags] <url> [<url>...]\n\n")
		fmt.Fprintf(stderr, "Audit whether an online store is ready for AI shopping agents.\n")
		fmt.Fprintf(stderr, "A URL without a scheme is treated as https.\n\nFlags:\n")
		fs.PrintDefaults()
		fmt.Fprintf(stderr, "\nExit status: 0 ok, 1 score below -fail-under, 2 usage or audit error.\n")
	}
	return fs
}

// parse reads flags that may appear before, between and after the URLs.
func parse(fs *flag.FlagSet, c *config, args []string) error {
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return err
		}
		rest = fs.Args()
		if len(rest) == 0 {
			return nil
		}
		c.targets = append(c.targets, rest[0])
		rest = rest[1:]
	}
}

func (c *config) validate() error {
	switch {
	case c.json && c.markdown:
		return errors.New("-json and -markdown cannot be combined")
	case c.failUnder < 0 || c.failUnder > 100:
		return errors.New("-fail-under must be between 0 and 100")
	case c.timeout <= 0:
		return errors.New("-timeout must be positive")
	case c.maxBodyKiB < 1:
		return errors.New("-max-body must be at least 1 KiB")
	case c.concurrency < 1 || c.concurrency > 8:
		return errors.New("-concurrency must be between 1 and 8")
	case len(c.targets) == 0:
		return errors.New("no URL given")
	}
	return nil
}

// Run executes the command and returns the process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, env Env) int {
	var c config
	fs := newFlagSet(&c, stderr)
	if err := parse(fs, &c, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitError
	}
	if c.showVersion {
		fmt.Fprintf(stdout, "agentready %s\n", env.Version)
		return ExitOK
	}
	if err := c.validate(); err != nil {
		fmt.Fprintf(stderr, "agentready: %v\n", err)
		if len(c.targets) == 0 {
			fs.Usage()
		}
		return ExitError
	}

	opts := fetch.Options{
		Timeout:      c.timeout,
		MaxBodyBytes: c.maxBodyKiB << 10,
		AllowPrivate: c.allowPrivate,
		UserAgent:    c.userAgent,
	}
	if opts.UserAgent == "" {
		opts.UserAgent = fmt.Sprintf("agentready/%s (+https://github.com/lazy-ants/agent-ready-store)", env.Version)
	}
	if env.ConfigureFetch != nil {
		env.ConfigureFetch(&opts)
	}

	outcomes := audit.RunAll(ctx, fetch.New(opts), c.targets, c.concurrency)
	return output(stdout, stderr, &c, outcomes)
}

func output(stdout, stderr io.Writer, c *config, outcomes []audit.Outcome) int {
	code := ExitOK
	for _, o := range outcomes {
		switch {
		case o.Err != nil:
			fmt.Fprintf(stderr, "agentready: %s: %v\n", o.Target, o.Err)
			code = ExitError
		case c.failUnder > 0 && o.Report.Score < c.failUnder && code == ExitOK:
			code = ExitBelowThreshold
		}
	}

	if c.json {
		if err := report.JSON(stdout, outcomes); err != nil {
			fmt.Fprintf(stderr, "agentready: writing output: %v\n", err)
			return ExitError
		}
		return code
	}

	first := true
	for _, o := range outcomes {
		if o.Err != nil {
			continue
		}
		if !first {
			fmt.Fprintln(stdout)
		}
		first = false
		var err error
		if c.markdown {
			err = report.Markdown(stdout, o.Report)
		} else {
			err = report.Table(stdout, o.Report, c.verbose)
		}
		if err != nil {
			fmt.Fprintf(stderr, "agentready: writing output: %v\n", err)
			return ExitError
		}
		if c.failUnder > 0 && o.Report.Score < c.failUnder {
			fmt.Fprintf(stderr, "agentready: %s scored %d, below the required %d\n", o.Target, o.Report.Score, c.failUnder)
		}
	}
	return code
}
