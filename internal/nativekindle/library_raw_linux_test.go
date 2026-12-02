//go:build linux

package nativekindle

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func rawLinuxFixture(t *testing.T) (string, string) {
	t.Helper()
	var fs unix.Statfs_t
	if unix.Statfs("/dev/shm", &fs) != nil || fs.Type != unix.TMPFS_MAGIC {
		t.Skip("synthetic private tmpfs fixture unavailable")
	}
	parent, err := os.MkdirTemp("/dev/shm", "kindlesyncer-raw-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(parent) }) // Entirely synthetic test-owned tree.
	leaf := filepath.Join(parent, "capture")
	if os.Mkdir(leaf, 0700) != nil {
		t.Fatal("fixture")
	}
	return parent, leaf
}
func TestLibraryRawLinuxFlowAndExpiryCleanup(t *testing.T) {
	parent, leaf := rawLinuxFixture(t)
	dir, err := openRawDirectoryAt(parent, "capture", uint32(os.Geteuid()), uint32(os.Getegid()), false)
	if err != nil {
		t.Fatal("fixture")
	}
	expiry := make(chan time.Time, 1)
	store := newLibraryRawCapture(dir, debugNow.Add(time.Minute), func() time.Time { return debugNow }, nil, expiry, func() bool { return true })
	t.Cleanup(store.Close)
	calls := 0
	client, _ := NewLibrary(debugCreds(), rawDoer(&calls), func() time.Time { return debugNow })
	_, _ = client.ReadLibrary(store.WithConsent(context.Background()))
	entries, err := os.ReadDir(leaf)
	if err != nil || len(entries) != 1 || calls != 3 {
		t.Fatal("private capture flow failed")
	}
	file := filepath.Join(leaf, entries[0].Name())
	info, _ := os.Stat(file)
	data, _ := os.ReadFile(file)
	records := rawRecords(t, data)
	if info.Mode().Perm() != 0600 || len(records) != 6 || !bytes.Equal(records[5].Body, []byte(rawCatalog)) {
		t.Fatal("raw error not recoverable from private 0600 file")
	}
	unknown := filepath.Join(leaf, "unknown")
	if os.WriteFile(unknown, []byte("SYNTHETIC-UNKNOWN"), 0600) != nil {
		t.Fatal("fixture")
	}
	expiry <- debugNow.Add(time.Minute)
	select {
	case <-store.done:
	case <-time.After(time.Second):
		t.Fatal("independent timer did not run")
	}
	store.Close() // Synchronize with any in-progress cleanup, not a provider call.
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("expiry did not delete owned capture")
	}
	if _, err := os.Stat(unknown); err != nil {
		t.Fatal("removed unknown file")
	}
}

func TestLibraryRawLinuxPrivateFilesAndGuards(t *testing.T) {
	parent, leaf := rawLinuxFixture(t)
	open := func() (rawDirectory, error) {
		return openRawDirectoryAt(parent, "capture", uint32(os.Geteuid()), uint32(os.Getegid()), false)
	}
	dir, err := open()
	if err != nil {
		t.Fatal("valid private tmpfs rejected")
	}
	defer dir.close()
	name := "library-" + strings.Repeat("a", 32) + ".jsonl"
	file, id, err := dir.create(name)
	if err != nil {
		t.Fatal("safe exclusive creation failed")
	}
	if dir.private(file, id) != nil {
		t.Fatal("valid private file rejected")
	}
	if _, err := file.Write([]byte("PRIVATE-RAW-MARKER")); err != nil {
		t.Fatal(err)
	}
	if os.Chmod(filepath.Join(leaf, name), 0644) != nil {
		t.Fatal("fixture")
	}
	if dir.private(file, id) == nil {
		t.Fatal("continued capture into non-private file")
	}
	_ = os.Chmod(filepath.Join(leaf, name), 0600)
	_ = file.Close()
	st, err := os.Stat(filepath.Join(leaf, name))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("capture not 0600")
	}
	if _, _, err := dir.create(name); err == nil {
		t.Fatal("overwrote capture")
	}
	if err := dir.remove(name, id); err != nil {
		t.Fatal("own capture cleanup failed")
	}
	target := filepath.Join(leaf, "unknown-target")
	if os.WriteFile(target, []byte("UNKNOWN-MARKER"), 0600) != nil {
		t.Fatal("fixture")
	}
	if os.Symlink(target, filepath.Join(leaf, name)) != nil {
		t.Fatal("fixture")
	}
	if _, _, err := dir.create(name); err == nil {
		t.Fatal("followed symlink")
	}
	if err := dir.remove(name, id); err == nil {
		t.Fatal("removed a substituted unknown symlink")
	}
	if data, _ := os.ReadFile(target); string(data) != "UNKNOWN-MARKER" {
		t.Fatal("changed unknown file")
	}
	if _, _, err := dir.create("../outside"); err == nil {
		t.Fatal("accepted non-random path")
	}
	if os.Chmod(leaf, 0755) != nil {
		t.Fatal("fixture")
	}
	if _, err := open(); err == nil {
		t.Fatal("accepted non-private directory")
	}
	if _, _, err := dir.create("library-" + strings.Repeat("b", 32) + ".jsonl"); err == nil {
		t.Fatal("failed to revalidate directory permissions")
	}
	_ = os.Chmod(leaf, 0700)
	if _, err := openRawDirectoryAt(parent, "capture", uint32(os.Geteuid()+1), uint32(os.Getegid()), false); err == nil {
		t.Fatal("accepted wrong owner")
	}
	link := filepath.Join(parent, "symlink")
	_ = os.Symlink(leaf, link)
	if _, err := openRawDirectoryAt(parent, "symlink", uint32(os.Geteuid()), uint32(os.Getegid()), false); err == nil {
		t.Fatal("followed directory symlink")
	}
	disk := t.TempDir()
	_ = os.Mkdir(filepath.Join(disk, "capture"), 0700)
	var diskFS unix.Statfs_t
	_ = unix.Statfs(disk, &diskFS)
	if diskFS.Type != unix.TMPFS_MAGIC {
		if _, err := openRawDirectoryAt(disk, "capture", uint32(os.Geteuid()), uint32(os.Getegid()), false); err == nil {
			t.Fatal("accepted persistent filesystem")
		}
	}
}
