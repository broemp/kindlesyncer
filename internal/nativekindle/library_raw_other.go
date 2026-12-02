//go:build !linux

package nativekindle

// This opt-in requires Linux tmpfs and descriptor-relative no-follow guards.
// Unsupported platforms disable capture rather than weakening the guarantee.
func openRawDirectory() (rawDirectory, error) { return nil, ErrLibraryRawUnavailable }
