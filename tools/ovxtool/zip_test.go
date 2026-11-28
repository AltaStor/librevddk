// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// The archive depends only on the names and contents of the files, under the directory's name.
func TestZipIsReproducible(t *testing.T) {
	when := time.Unix(1764288000, 0).UTC()
	build := func(order []string) []byte {
		dir := filepath.Join(t.TempDir(), "kit-1")
		for _, n := range order {
			p := filepath.Join(dir, filepath.FromSlash(n))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("content of "+n), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var b bytes.Buffer
		if err := writeZip(&b, dir, when); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	a := build([]string{"bin/vixDiskLib.dll", "README.md", "LICENSE"})
	b := build([]string{"LICENSE", "README.md", "bin/vixDiskLib.dll"})
	if !bytes.Equal(a, b) {
		t.Fatal("the archive depends on the order the files were made in")
	}
	r, err := zip.NewReader(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
		if !f.Modified.Equal(when) {
			t.Errorf("%s: time %v", f.Name, f.Modified)
		}
	}
	if want := []string{"kit-1/LICENSE", "kit-1/README.md", "kit-1/bin/vixDiskLib.dll"}; !reflect.DeepEqual(names, want) {
		t.Errorf("entries %v, want %v", names, want)
	}
}

func TestZipRefusesLinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", filepath.Join(dir, "lib64")); err != nil {
		t.Fatal(err)
	}
	if err := writeZip(&bytes.Buffer{}, dir, time.Unix(0, 0)); err == nil {
		t.Fatal("a link went into the archive")
	}
}
