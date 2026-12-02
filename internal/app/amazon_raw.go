package app

import (
	"errors"
	"io"
	"log"
	"time"

	"kindlesyncer/internal/nativekindle"
)

// Raw capture is a separate, shorter opt-in, not enabled by redacted tracing.
// A process timer deletes its owned files at expiry; Run also closes it on every
// shutdown/early-return path. No directory is created or persisted by the app.
func amazonRawDebugDeadline(lookup func(string) (string, bool), clock func() time.Time) (time.Time, error) {
	raw, present := lookup("KINDLESYNCER_AMAZON_RAW_DEBUG_UNTIL")
	if !present {
		return time.Time{}, nil
	}
	if len(raw) > 35 || !amazonDebugTimestamp.MatchString(raw) {
		return time.Time{}, errors.New("invalid raw capture expiry")
	}
	until, err := time.Parse(time.RFC3339Nano, raw)
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	if err != nil || until.After(now.Add(15*time.Minute)) {
		return time.Time{}, errors.New("invalid raw capture expiry")
	}
	if !now.Before(until) {
		return time.Time{}, nil
	}
	return until, nil
}

func startAmazonRawDebug(until time.Time, clock func() time.Time, stdout io.Writer) LibraryRawLifecycle {
	if until.IsZero() {
		return nil
	}
	logger := log.New(stdout, "", log.LstdFlags|log.LUTC)
	store, err := nativekindle.NewLibraryRawCapture(until, clock, logger.Printf)
	if err != nil {
		logger.Printf("event=amazon_library_raw_capture outcome=capture_unavailable")
		return nil
	}
	if store == nil {
		return nil
	}
	return store
}
