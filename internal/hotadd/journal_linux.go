// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package hotadd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// The journal's ownership lock and owner check: an exclusive flock, which the kernel releases when the process dies.

// privateJournal checks that the journal directory belongs to the effective user and that no one else can write to it.
func privateJournal(dir string, st os.FileInfo) error {
	if st.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("journal %s is writable by group or others", dir)
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) != os.Geteuid() {
		return fmt.Errorf("journal %s is owned by uid %d, not %d", dir, sys.Uid, os.Geteuid())
	}
	return nil
}

func (j *Journal) lockFile(id string, nonblock bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(j.dir, id+".lock"), os.O_RDWR|os.O_CREATE|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	how := unix.LOCK_EX
	if nonblock {
		how |= unix.LOCK_NB
	}
	if err := unix.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// heldElsewhere reports a lock that a live owner holds.
func heldElsewhere(err error) bool { return errors.Is(err, unix.EWOULDBLOCK) }
