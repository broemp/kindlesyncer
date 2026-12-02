package app

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"kindlesyncer/internal/config"
)

// Execute runs the CLI with injected dependencies and output streams.
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer, deps Dependencies) int {
	fs := flag.NewFlagSet("kindlesyncer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "", "path to JSON configuration")
	once := fs.Bool("once", false, "poll once and exit")
	healthURL := fs.String("healthcheck-url", "", "check a loopback health endpoint and exit")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Usage: kindlesyncer --config PATH [--once] | --healthcheck-url URL\nRead-only Kindle and KOReader observer\n  --config PATH          path to JSON configuration\n  --once                 poll once and exit\n  --healthcheck-url URL  check an IPv4 loopback /health endpoint\n  --help                 show help")
	}
	err := fs.Parse(args)
	if err == flag.ErrHelp {
		return 0
	}
	if err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "kindlesyncer: invalid arguments (use --help)")
		return 2
	}
	healthSet, conflict := false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "healthcheck-url":
			healthSet = true
		case "config", "once":
			conflict = true
		}
	})
	if healthSet {
		if conflict {
			fmt.Fprintln(stderr, "kindlesyncer: invalid arguments (use --help)")
			return 2
		}
		if !checkHealth(ctx, *healthURL) {
			fmt.Fprintln(stderr, "kindlesyncer: healthcheck failed")
			return 1
		}
		return 0
	}
	if *path == "" {
		fmt.Fprintln(stderr, "kindlesyncer: invalid arguments (use --help)")
		return 2
	}
	load := deps.LoadConfig
	if load == nil {
		load = config.Load
	}
	cfg, err := load(*path)
	if err == nil {
		lookup := deps.LookupEnv
		if lookup == nil {
			lookup = os.LookupEnv
		}
		deps.LibraryDebug, err = amazonDebugOptions(lookup, deps.Clock, stdout)
		if err == nil {
			var until time.Time
			until, err = amazonRawDebugDeadline(lookup, deps.Clock)
			if err == nil {
				var creds config.Credentials
				creds, err = cfg.Credentials(lookup)
				if err == nil {
					deps.LibraryRaw = startAmazonRawDebug(until, deps.Clock, stdout)
					err = Run(ctx, cfg, creds, *once, deps)
				}
			}
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "kindlesyncer: unable to start or run observer")
		return 1
	}
	return 0
}
