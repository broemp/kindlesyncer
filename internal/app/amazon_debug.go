package app

import (
	"errors"
	"io"
	"log"
	"regexp"
	"time"

	"kindlesyncer/internal/nativekindle"
)

var amazonDebugTimestamp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$`)

// Temporary process opt-in, resolved once at startup, never from a tenant or
// provider credential. Expired timestamps disable tracing, including emissions
// from in-flight requests. Remove/unset the environment variable after use.
func amazonDebugOptions(lookup func(string) (string, bool), clock func() time.Time, stdout io.Writer) (nativekindle.LibraryDebugOptions, error) {
	raw, present := lookup("KINDLESYNCER_AMAZON_DEBUG_UNTIL")
	if !present {
		return nativekindle.LibraryDebugOptions{}, nil
	}
	if clock == nil {
		clock = time.Now
	}
	if len(raw) > 35 || !amazonDebugTimestamp.MatchString(raw) {
		return nativekindle.LibraryDebugOptions{}, errors.New("invalid Amazon debug expiry")
	}
	until, err := time.Parse(time.RFC3339Nano, raw)
	now := clock()
	if err != nil || until.After(now.Add(time.Hour)) {
		return nativekindle.LibraryDebugOptions{}, errors.New("invalid Amazon debug expiry")
	}
	if !now.Before(until) {
		return nativekindle.LibraryDebugOptions{}, nil
	}
	// Use the existing standard Go structured-log style, with a dedicated stdout
	// logger rather than changing the process-global logger or its destination.
	logger := log.New(stdout, "", log.LstdFlags|log.LUTC)
	return nativekindle.LibraryDebugOptions{Until: until, Printf: logger.Printf}, nil
}
