// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// cmdZip writes a zip archive of a directory that depends only on the files' names and contents: the entries are
// sorted, every one has the given time, and the directory's name is the archive's top folder. The Windows kits are
// zip archives (D-A007).
func cmdZip(args []string) error {
	flags := flag.NewFlagSet("zip", flag.ContinueOnError)
	out := flags.String("o", "", "archive to write")
	mtime := flags.Int64("mtime", 0, "time of every entry, in seconds since 1970 (the commit time)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *out == "" || flags.NArg() != 1 {
		return fmt.Errorf("usage: ovxtool zip -o OUT.zip [-mtime SECONDS] DIR")
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	if err := writeZip(f, flags.Arg(0), time.Unix(*mtime, 0).UTC()); err != nil {
		f.Close()
		os.Remove(*out)
		return err
	}
	return f.Close()
}

func writeZip(w io.Writer, dir string, when time.Time) error {
	top := filepath.Base(filepath.Clean(dir))
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s: a link cannot go into a zip kit", path)
		case d.Type().IsRegular():
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	zw := zip.NewWriter(w)
	for _, name := range files {
		h := &zip.FileHeader{Name: top + "/" + name, Method: zip.Deflate, Modified: when}
		h.SetMode(0o644)
		e, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		src, err := os.Open(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		_, err = io.Copy(e, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	return zw.Close()
}
