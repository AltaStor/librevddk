// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func sbomInfo(deps ...*debug.Module) *debug.BuildInfo {
	return &debug.BuildInfo{
		GoVersion: "go1.26.8",
		Path:      "github.com/AltaStor/librevddk/cabi",
		Deps:      deps,
		Settings:  []debug.BuildSetting{{Key: "-buildmode", Value: "c-shared"}, {Key: "CGO_ENABLED", Value: "1"}, {Key: "GOOS", Value: "linux"}},
	}
}

func TestSBOMDocument(t *testing.T) {
	govmomi := &debug.Module{Path: "github.com/vmware/govmomi", Version: "v0.56.0", Sum: "h1:x"}
	xsys := &debug.Module{Path: "golang.org/x/sys", Version: "v0.48.0", Sum: "h1:y"}
	bins := []sbomBinary{
		{Name: "librevddk-admin", SHA: "bb", Info: &debug.BuildInfo{GoVersion: "go1.26.8", Deps: []*debug.Module{govmomi}, Settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "0"}}}},
		{Name: "libvixDiskLib.so.8.0.3", SHA: "aa", Info: sbomInfo(xsys, govmomi)},
	}
	var a, b bytes.Buffer
	when := time.Unix(1760000000, 0).UTC()
	if err := writeSBOM(&a, "0.7.0", "abc123", when, bins); err != nil {
		t.Fatal(err)
	}
	if err := writeSBOM(&b, "0.7.0", "abc123", when, []sbomBinary{bins[1], bins[0]}); err != nil {
		t.Fatal(err)
	}
	if a.String() != b.String() {
		t.Fatal("the document depends on the order of the inputs")
	}
	var d spdxDoc
	if err := json.Unmarshal(a.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.SPDXVersion != "SPDX-2.3" || d.CreationInfo.Created != "2025-10-09T08:53:20Z" {
		t.Fatalf("header %+v", d)
	}
	names := map[string]spdxPackage{}
	for _, p := range d.Packages {
		names[p.Name] = p
	}
	if p := names["github.com/vmware/govmomi"]; p.LicenseConcluded != "Apache-2.0" || p.VersionInfo != "v0.56.0" {
		t.Fatalf("govmomi %+v", p)
	}
	if p := names["libvixDiskLib.so.8.0.3"]; len(p.Checksums) != 1 || p.Checksums[0].ChecksumValue != "aa" {
		t.Fatalf("library %+v", p)
	}
	if _, ok := names["GNU C Library (glibc)"]; !ok {
		t.Fatal("the library's dynamic glibc dependency is missing")
	}
	if len(names) != 6 { // 2 binaries, Go, 2 modules, glibc
		t.Fatalf("%d packages: %v", len(names), names)
	}
}

// The Windows DLL contains parts of the mingw-w64 runtime and of libgcc and uses the Universal C Runtime; it does
// not depend on glibc.
func TestSBOMWindowsDLL(t *testing.T) {
	xsys := &debug.Module{Path: "golang.org/x/sys", Version: "v0.48.0", Sum: "h1:y"}
	info := sbomInfo(xsys)
	info.Settings = []debug.BuildSetting{{Key: "-buildmode", Value: "c-archive"}, {Key: "CGO_ENABLED", Value: "1"},
		{Key: "GOOS", Value: "windows"}}
	var buf bytes.Buffer
	if err := writeSBOM(&buf, "26.11.28", "abc", time.Unix(0, 0).UTC(), []sbomBinary{{Name: "vixDiskLib.dll", SHA: "cc", Info: info}}); err != nil {
		t.Fatal(err)
	}
	var d spdxDoc
	if err := json.Unmarshal(buf.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	names := map[string]spdxPackage{}
	for _, p := range d.Packages {
		names[p.Name] = p
	}
	if p := names["mingw-w64 runtime (mingw-w64-crt)"]; p.LicenseDeclared != "ZPL-2.1" {
		t.Errorf("mingw-w64 runtime %+v", p)
	}
	if p := names["libgcc"]; p.LicenseDeclared != "GPL-3.0-or-later WITH GCC-exception-3.1" {
		t.Errorf("libgcc %+v", p)
	}
	if _, ok := names["Universal C Runtime (api-ms-win-crt)"]; !ok {
		t.Error("the DLL's Universal C Runtime dependency is missing")
	}
	if _, ok := names["GNU C Library (glibc)"]; ok {
		t.Error("the DLL depends on glibc")
	}
}

// The versions of the statically linked C code are those the Windows build container pins.
func TestSBOMWindowsVersionsPinned(t *testing.T) {
	cf, err := os.ReadFile("../container/Containerfile.win64")
	if err != nil {
		t.Fatal(err)
	}
	pin := func(arg string) string {
		m := regexp.MustCompile(`(?m)^ARG ` + arg + `=([0-9.]+)`).FindSubmatch(cf)
		if m == nil {
			t.Fatalf("no ARG %s in Containerfile.win64", arg)
		}
		return string(m[1])
	}
	want := map[string]string{"SPDXRef-C-mingw-w64-crt": pin("MINGW_CRT"), "SPDXRef-C-libgcc": pin("MINGW_GCC")}
	for _, c := range windowsCRuntime {
		if c.VersionInfo != want[c.SPDXID] {
			t.Errorf("%s: version %s, the container pins %s", c.SPDXID, c.VersionInfo, want[c.SPDXID])
		}
	}
}

// A module whose license has not been reviewed, or a replaced module,
// fails the SBOM instead of being listed without a license.
func TestSBOMRefusesUnreviewedModules(t *testing.T) {
	when := time.Unix(0, 0)
	unknown := []sbomBinary{{Name: "lib", Info: sbomInfo(&debug.Module{Path: "example.com/new", Version: "v1.0.0"})}}
	if err := writeSBOM(&bytes.Buffer{}, "v", "c", when, unknown); err == nil || !strings.Contains(err.Error(), "example.com/new") {
		t.Fatalf("unknown module: %v", err)
	}
	replaced := []sbomBinary{{Name: "lib", Info: sbomInfo(&debug.Module{Path: "golang.org/x/sys", Version: "v0.48.0", Replace: &debug.Module{Path: "example.com/fork"}})}}
	if err := writeSBOM(&bytes.Buffer{}, "v", "c", when, replaced); err == nil || !strings.Contains(err.Error(), "replaced") {
		t.Fatalf("replaced module: %v", err)
	}
}
