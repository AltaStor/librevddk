// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package logx

import (
	"os"
	"testing"
)

// assertPrivate fails the test unless dir is closed to group and others.
func assertPrivate(t *testing.T, dir string) {
	t.Helper()
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("directory mode %v", fi.Mode())
	}
}

// makeShared makes dir writable by everyone.
func makeShared(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0o777)
}
