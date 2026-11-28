// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf16"
)

var le = binary.LittleEndian

// The test image has one section at this address; the export directory starts it and the resources follow.
const testSectionRVA = 0x1000

func utf16z(s string) []byte {
	var b bytes.Buffer
	for _, u := range utf16.Encode([]rune(s)) {
		binary.Write(&b, le, u)
	}
	b.Write([]byte{0, 0})
	return b.Bytes()
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// verBlock is one block of a version resource; a text value counts its length in UTF-16 units.
func verBlock(key string, value []byte, text bool, children ...[]byte) []byte {
	var b bytes.Buffer
	b.Write(make([]byte, 6))
	b.Write(utf16z(key))
	pad4(&b)
	b.Write(value)
	for _, c := range children {
		pad4(&b)
		b.Write(c)
	}
	out := b.Bytes()
	le.PutUint16(out, uint16(len(out)))
	n := len(value)
	if text {
		n /= 2
		le.PutUint16(out[4:], 1)
	}
	le.PutUint16(out[2:], uint16(n))
	return out
}

func testVersionInfo(strs [][2]string) []byte {
	fixed := make([]byte, 52)
	le.PutUint32(fixed, 0xFEEF04BD)
	le.PutUint32(fixed[4:], 0x10000)
	le.PutUint32(fixed[8:], 26<<16|11)
	le.PutUint32(fixed[12:], 8<<16)
	le.PutUint32(fixed[16:], 26<<16|11)
	le.PutUint32(fixed[20:], 8<<16)
	var entries [][]byte
	for _, s := range strs {
		entries = append(entries, verBlock(s[0], utf16z(s[1]), true))
	}
	table := verBlock("040904B0", nil, true, entries...)
	return verBlock("VS_VERSION_INFO", fixed, false, verBlock("StringFileInfo", nil, true, table))
}

// testPE builds a PE32+ DLL whose section holds an export directory for names, sorted as given, and a version
// resource. The export named forwarded points into the export directory, as a forwarder does.
func testPE(t *testing.T, dll string, names []string, forwarded string, version []byte) string {
	t.Helper()
	n := uint32(len(names))
	var sec bytes.Buffer
	sec.Write(make([]byte, 40+10*n))
	strRVA := func(s string) uint32 {
		rva := testSectionRVA + uint32(sec.Len())
		sec.WriteString(s)
		sec.WriteByte(0)
		return rva
	}
	// The buffer grows as strings are added, so its bytes are taken after each one.
	dllRVA := strRVA(dll)
	le.PutUint32(sec.Bytes()[12:], dllRVA)
	for i, name := range names {
		nameRVA := strRVA(name)
		fn := uint32(0x2000 + 16*i)
		if name == forwarded {
			fn = strRVA("OTHER.Function")
		}
		b := sec.Bytes()
		le.PutUint32(b[40+4*i:], fn)
		le.PutUint32(b[40+4*n+4*uint32(i):], nameRVA)
		le.PutUint16(b[40+8*n+2*uint32(i):], uint16(i))
	}
	b := sec.Bytes()
	le.PutUint32(b[16:], 1)
	le.PutUint32(b[20:], n)
	le.PutUint32(b[24:], n)
	le.PutUint32(b[28:], testSectionRVA+40)
	le.PutUint32(b[32:], testSectionRVA+40+4*n)
	le.PutUint32(b[36:], testSectionRVA+40+8*n)
	exportSize := uint32(sec.Len())

	// Resources: type 16, name 1, language 0x409, then the data entry and the data.
	pad4(&sec)
	res := uint32(sec.Len())
	rdir := func(id, target uint32) {
		d := make([]byte, 24)
		le.PutUint16(d[14:], 1)
		le.PutUint32(d[16:], id)
		le.PutUint32(d[20:], target)
		sec.Write(d)
	}
	rdir(16, 0x80000000|24)
	rdir(1, 0x80000000|48)
	rdir(0x409, 72)
	entry := make([]byte, 16)
	le.PutUint32(entry, testSectionRVA+res+88)
	le.PutUint32(entry[4:], uint32(len(version)))
	sec.Write(entry)
	sec.Write(version)
	resSize := uint32(sec.Len()) - res

	var f bytes.Buffer
	dos := make([]byte, 0x40)
	copy(dos, "MZ")
	le.PutUint32(dos[0x3c:], 0x40)
	f.Write(dos)
	f.WriteString("PE\x00\x00")
	binary.Write(&f, le, pe.FileHeader{Machine: pe.IMAGE_FILE_MACHINE_AMD64, NumberOfSections: 1,
		SizeOfOptionalHeader: 240, Characteristics: pe.IMAGE_FILE_DLL | pe.IMAGE_FILE_EXECUTABLE_IMAGE})
	oh := pe.OptionalHeader64{Magic: 0x20b, SectionAlignment: 0x1000, FileAlignment: 0x200, SizeOfImage: 0x3000,
		SizeOfHeaders: 0x200, DllCharacteristics: 0x160, NumberOfRvaAndSizes: 16}
	oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT] = pe.DataDirectory{VirtualAddress: testSectionRVA, Size: exportSize}
	oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE] = pe.DataDirectory{VirtualAddress: testSectionRVA + res,
		Size: resSize}
	binary.Write(&f, le, oh)
	raw := (uint32(sec.Len()) + 0x1ff) &^ 0x1ff
	binary.Write(&f, le, pe.SectionHeader32{Name: [8]uint8{'.', 'd', 'a', 't', 'a'}, VirtualSize: uint32(sec.Len()),
		VirtualAddress: testSectionRVA, SizeOfRawData: raw, PointerToRawData: 0x200})
	f.Write(make([]byte, 0x200-f.Len()))
	f.Write(sec.Bytes())
	f.Write(make([]byte, int(raw)-sec.Len()))

	path := filepath.Join(t.TempDir(), dll)
	if err := os.WriteFile(path, f.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func openTestPE(t *testing.T, path string) *peImage {
	t.Helper()
	f, err := pe.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return newPEImage(f)
}

func TestPEExportsAndVersion(t *testing.T) {
	version := testVersionInfo([][2]string{{"ProductName", "LibreVDDK"}, {"ProductVersion", "26.11.08"}})
	path := testPE(t, "vixDiskLib.dll", []string{"VixDiskLib_Close", "VixDiskLib_Exit", "VixDiskLib_Open"},
		"VixDiskLib_Exit", version)
	im := openTestPE(t, path)

	ex, err := im.exports()
	if err != nil {
		t.Fatal(err)
	}
	want := &peExports{DLLName: "vixDiskLib.dll", Functions: 3,
		Names: []string{"VixDiskLib_Close", "VixDiskLib_Exit", "VixDiskLib_Open"}, Forwarded: []string{"VixDiskLib_Exit"}}
	if !reflect.DeepEqual(ex, want) {
		t.Errorf("exports:\n got %+v\nwant %+v", ex, want)
	}

	vi, err := im.versionInfo()
	if err != nil {
		t.Fatal(err)
	}
	if vi.FileVersion != [4]uint16{26, 11, 8, 0} || vi.ProductVersion != vi.FileVersion {
		t.Errorf("version numbers: file %v, product %v", vi.FileVersion, vi.ProductVersion)
	}
	wantStrings := map[string]string{"ProductName": "LibreVDDK", "ProductVersion": "26.11.08"}
	if !reflect.DeepEqual(vi.Strings, wantStrings) {
		t.Errorf("version strings: got %v, want %v", vi.Strings, wantStrings)
	}
}

func TestImportLibraryNames(t *testing.T) {
	names := []string{"__imp_VixDiskLib_Open", "VixDiskLib_Open", "__imp_VixDiskLib_Close", "VixDiskLib_Close",
		"_head_vixDiskLib_dll"}
	var table bytes.Buffer
	binary.Write(&table, binary.BigEndian, uint32(len(names)))
	table.Write(make([]byte, 4*len(names)))
	for _, n := range names {
		table.WriteString(n)
		table.WriteByte(0)
	}
	var ar bytes.Buffer
	ar.WriteString("!<arch>\n")
	fmt.Fprintf(&ar, "%-16s%-12s%-6s%-6s%-8s%-10d`\n", "/", "0", "0", "0", "0", table.Len())
	ar.Write(table.Bytes())
	path := filepath.Join(t.TempDir(), "vixDiskLib.lib")
	if err := os.WriteFile(path, ar.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := importLibraryNames(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"VixDiskLib_Close", "VixDiskLib_Open"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestVersionWords(t *testing.T) {
	if w, err := versionWords("26.12.08"); err != nil || w != [4]uint16{26, 12, 8, 0} {
		t.Errorf("26.12.08: got %v, %v", w, err)
	}
	for _, bad := range []string{"26.12", "26.12.08.1", "26.x.08"} {
		if _, err := versionWords(bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestAllowedImports(t *testing.T) {
	allowed := []string{"KERNEL32.dll", "api-ms-win-crt-*-l1-1-0.dll"}
	for name, want := range map[string]bool{
		"KERNEL32.dll":                      true,
		"kernel32.DLL":                      true,
		"api-ms-win-crt-heap-l1-1-0.dll":    true,
		"API-MS-WIN-CRT-STDIO-L1-1-0.DLL":   true,
		"api-ms-win-crt-heap-l1-1-1.dll":    false,
		"libwinpthread-1.dll":               false,
		"msvcrt.dll":                        false,
		"api-ms-win-core-synch-l1-2-0.dll ": false,
	} {
		if got := matchesAny(allowed, name); got != want {
			t.Errorf("%q: got %v, want %v", name, got, want)
		}
	}
}
