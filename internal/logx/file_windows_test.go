// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package logx

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// assertPrivate fails the test unless the access list of dir admits only this user, SYSTEM and the Administrators.
func assertPrivate(t *testing.T, dir string) {
	t.Helper()
	me, owner, err := tokenSIDs()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if !closedToOthers(sd, me, owner) {
		t.Fatalf("%s is open to others: %s", dir, sd)
	}
}

// makeShared makes dir with an access list that gives everyone full control.
func makeShared(t *testing.T, dir string) {
	t.Helper()
	mkdirWith(t, dir, "D:P(A;OICI;FA;;;WD)")
}

func mkdirWith(t *testing.T, dir, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.CreateDirectory(name, &sa); err != nil {
		t.Fatal(err)
	}
}

// The library's own folder is accepted again on the next run; a folder that grants read access to the local
// users is refused as one that grants them everything.
func TestPrivateDirOnWindows(t *testing.T) {
	base := t.TempDir()
	own := filepath.Join(base, "own")
	if err := privateDir(own); err != nil {
		t.Fatalf("new folder refused: %v", err)
	}
	if err := privateDir(own); err != nil {
		t.Fatalf("existing own folder refused: %v", err)
	}
	assertPrivate(t, own)

	readable := filepath.Join(base, "readable")
	mkdirWith(t, readable, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FR;;;BU)")
	if err := privateDir(readable); err == nil {
		t.Fatal("a folder the local users can read was accepted")
	}
}

// A link in place of the log file is refused, and the file it points to stays untouched.
func TestOpenLogRefusesLinkOnWindows(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.log")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.log")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("this account cannot create symbolic links: %v", err)
	}
	if f, err := openLog(link); err == nil {
		f.Close()
		t.Fatal("a link was opened as the log file")
	}
	f, err := openLog(target)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("line\n")
	f.Close()
	if got := readAll(t, target); got != "line\n" {
		t.Fatalf("target holds %q", got)
	}
}
