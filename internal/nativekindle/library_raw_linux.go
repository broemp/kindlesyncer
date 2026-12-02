//go:build linux

package nativekindle

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

type rawLinuxIdentity struct {
	device uint64
	inode  uint64
}
type rawLinuxDirectory struct {
	fd       int
	uid, gid uint32
	identity rawLinuxIdentity
}

func openRawDirectory() (rawDirectory, error) {
	return openRawDirectoryAt("/run", "kindlesyncer-debug", 10001, 10001, true)
}

// Both path components are opened without following symlinks. The descriptor
// anchors all later operations, so no pathname-based creation/removal is used.
func openRawDirectoryAt(parent, leaf string, uid, gid uint32, guardParent bool) (rawDirectory, error) {
	if leaf == "" || leaf == "." || leaf == ".." {
		return nil, ErrLibraryRawUnavailable
	}
	for _, c := range leaf {
		if c == '/' {
			return nil, ErrLibraryRawUnavailable
		}
	}
	pfd, err := unix.Open(parent, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrLibraryRawUnavailable
	}
	defer unix.Close(pfd)
	var parentStat unix.Stat_t
	if unix.Fstat(pfd, &parentStat) != nil || (guardParent && (parentStat.Uid != 0 || parentStat.Mode&0022 != 0)) {
		return nil, ErrLibraryRawUnavailable
	}
	fd, err := unix.Openat(pfd, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrLibraryRawUnavailable
	}
	d := &rawLinuxDirectory{fd: fd, uid: uid, gid: gid}
	if d.guard() != nil {
		unix.Close(fd)
		return nil, ErrLibraryRawUnavailable
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil {
		unix.Close(fd)
		return nil, ErrLibraryRawUnavailable
	}
	d.identity = rawLinuxIdentity{device: uint64(st.Dev), inode: st.Ino}
	return d, nil
}

func (d *rawLinuxDirectory) guard() error {
	var st unix.Stat_t
	var fs unix.Statfs_t
	if os.Geteuid() != int(d.uid) || os.Getegid() != int(d.gid) || unix.Fstat(d.fd, &st) != nil || unix.Fstatfs(d.fd, &fs) != nil || fs.Type != unix.TMPFS_MAGIC ||
		st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&07777 != 0700 || st.Uid != d.uid || st.Gid != d.gid ||
		(d.identity.inode != 0 && (uint64(st.Dev) != d.identity.device || st.Ino != d.identity.inode)) {
		return ErrLibraryRawUnavailable
	}
	return nil
}

func (d *rawLinuxDirectory) create(name string) (io.WriteCloser, any, error) {
	if !rawFilename(name) || d.guard() != nil {
		return nil, nil, ErrLibraryRawUnavailable
	}
	fd, err := unix.Openat(d.fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, nil, ErrLibraryRawUnavailable
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil {
		unix.Close(fd)
		// No raw data was written. Do not remove an unidentified entry.
		return nil, nil, ErrLibraryRawUnavailable
	}
	identity := rawLinuxIdentity{device: uint64(st.Dev), inode: st.Ino}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != d.uid || st.Gid != d.gid || st.Nlink != 1 || uint64(st.Dev) != d.identity.device {
		unix.Close(fd)
		_ = d.remove(name, identity)
		return nil, nil, ErrLibraryRawUnavailable
	}
	return os.NewFile(uintptr(fd), "[private-library-capture]"), identity, nil
}

func (d *rawLinuxDirectory) private(writer io.WriteCloser, identity any) error {
	file, ok := writer.(*os.File)
	id, valid := identity.(rawLinuxIdentity)
	if !ok || !valid || d.guard() != nil {
		return ErrLibraryRawUnavailable
	}
	var st unix.Stat_t
	if unix.Fstat(int(file.Fd()), &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != d.uid || st.Gid != d.gid || st.Nlink != 1 || uint64(st.Dev) != id.device || st.Ino != id.inode {
		return ErrLibraryRawUnavailable
	}
	return nil
}

func rawFilename(name string) bool {
	if len(name) != len("library-")+32+len(".jsonl") || name[:8] != "library-" || name[len(name)-6:] != ".jsonl" {
		return false
	}
	for _, c := range name[8:40] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (d *rawLinuxDirectory) remove(name string, identity any) error {
	id, ok := identity.(rawLinuxIdentity)
	if !ok || !rawFilename(name) || d.guard() != nil {
		return ErrLibraryRawUnavailable
	}
	var st unix.Stat_t
	err := unix.Fstatat(d.fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != d.uid || st.Gid != d.gid || uint64(st.Dev) != id.device || st.Ino != id.inode {
		return ErrLibraryRawUnavailable
	}
	if unix.Unlinkat(d.fd, name, 0) != nil {
		return ErrLibraryRawUnavailable
	}
	return nil
}

func (d *rawLinuxDirectory) close() error {
	if unix.Close(d.fd) != nil {
		return ErrLibraryRawUnavailable
	}
	return nil
}
