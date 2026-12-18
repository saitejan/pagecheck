// Command pagecheck checks web pages for common speed problems.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/mark3labs/mcp-go/server"

	"github.com/saitejan/pagecheck/check"
	"github.com/saitejan/pagecheck/mcpserver"
)

const usage = `pagecheck checks web pages for common speed problems.

Usage:
  pagecheck [flags] URL [URL...]
  pagecheck mcp          run as an MCP server on stdio

Flags:
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pagecheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output: text, markdown or json")
	concurrency := fs.Int("concurrency", 6, "how many files to fetch at once")
	timeout := fs.Duration("timeout", 15*time.Second, "timeout for each request")
	skipAssets := fs.Bool("html-only", false, "check only the HTML document, not its files")
	failOn := fs.String("fail-on", "none", "exit with code 1 if a finding is at least this severe: high, medium, low or none")
	version := fs.Bool("version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *version {
		fmt.Fprintln(stdout, "pagecheck", check.Version)
		return 0
	}
	switch *format {
	case "text", "markdown", "md", "json":
	default:
		fmt.Fprintf(stderr, "unknown format %q (use text, markdown or json)\n", *format)
		return 2
	}
	threshold, err := check.ParseSeverity(*failOn)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	c := check.New(check.Options{Concurrency: *concurrency, Timeout: *timeout, SkipAssets: *skipAssets})

	if fs.NArg() == 1 && fs.Arg(0) == "mcp" {
		if err := server.ServeStdio(mcpserver.New(c)); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return 2
	}

	var reps []*check.Report
	failed := false
	for _, u := range fs.Args() {
		rep, err := c.Check(ctx, u)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", u, err)
			failed = true
			continue
		}
		reps = append(reps, rep)
	}

	switch *format {
	case "text":
		check.WriteText(stdout, reps)
	case "markdown", "md":
		check.WriteMarkdown(stdout, reps)
	case "json":
		if err := check.WriteJSON(stdout, reps); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}

	if failed || (threshold > 0 && check.Worst(reps) >= threshold) {
		return 1
	}
	return 0
}
