// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The PE gate of the Windows library (D-A007): what abi-gate checks of the ELF library, in its PE form. The DLL
// exports the manifest's public functions by name and nothing else, imports only DLLs that are part of Windows,
// asks for ASLR and DEP, carries no timestamp and has a version resource with LibreVDDK's name.

// WinManifest is abi/vddk-8.0.3-win64/manifest.json. The functions come from the generation's manifest.
type WinManifest struct {
	Schema                   int               `json:"schema"`
	Generation               string            `json:"generation"`
	Reference                Reference         `json:"reference"`
	FunctionsFrom            string            `json:"functions_from"`
	DLL                      string            `json:"dll"`
	ImportLibrary            string            `json:"import_library"`
	Machine                  string            `json:"machine"`
	DllCharacteristics       []string          `json:"dll_characteristics"`
	AllowedImports           []string          `json:"allowed_imports"`
	ReferenceInternalExports int               `json:"reference_internal_exports"`
	VersionResource          map[string]string `json:"version_resource"`
	ForbiddenResourceText    []string          `json:"forbidden_resource_text"`
}

var peMachines = map[string]uint16{"AMD64": pe.IMAGE_FILE_MACHINE_AMD64}

var peDllCharacteristics = map[string]uint16{
	"DYNAMIC_BASE":    pe.IMAGE_DLLCHARACTERISTICS_DYNAMIC_BASE,
	"HIGH_ENTROPY_VA": pe.IMAGE_DLLCHARACTERISTICS_HIGH_ENTROPY_VA,
	"NX_COMPAT":       pe.IMAGE_DLLCHARACTERISTICS_NX_COMPAT,
}

func loadWinManifest(file string) (*WinManifest, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var m WinManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if m.Schema != 1 {
		return nil, fmt.Errorf("%s: unsupported schema %d", file, m.Schema)
	}
	if _, ok := peMachines[m.Machine]; !ok {
		return nil, fmt.Errorf("%s: unknown machine %q", file, m.Machine)
	}
	for _, c := range m.DllCharacteristics {
		if _, ok := peDllCharacteristics[c]; !ok {
			return nil, fmt.Errorf("%s: unknown DLL characteristic %q", file, c)
		}
	}
	for _, p := range m.AllowedImports {
		if _, err := path.Match(p, ""); err != nil {
			return nil, fmt.Errorf("%s: allowed import %q: %w", file, p, err)
		}
	}
	return &m, nil
}

// cmdPEGate validates the built DLL and its import library against the Windows manifest.
func cmdPEGate(args []string) error {
	fs := flag.NewFlagSet("pe-gate", flag.ContinueOnError)
	winPath := fs.String("manifest", "", "Windows ABI manifest")
	dir := fs.String("dir", "", "directory holding the DLL and its import library")
	version := fs.String("version", "", "build version the version resource must carry (YY.MM.DD)")
	implibDir := fs.String("implib", "", "directory of the import library, if not -dir; \"none\" for a kit without it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	wm, err := loadWinManifest(*winPath)
	if err != nil {
		return err
	}
	m, err := loadManifest(wm.FunctionsFrom)
	if err != nil {
		return err
	}
	var want []string
	for _, f := range m.Functions {
		if f.Exported {
			want = append(want, f.Name)
		}
	}
	sort.Strings(want)

	g := &gateResult{}
	dll := filepath.Join(*dir, wm.DLL)
	f, err := pe.Open(dll)
	g.check(err == nil, "PE image", dll)
	if err != nil {
		return fmt.Errorf("%s: %w", dll, err)
	}
	defer f.Close()
	im := newPEImage(f)

	fh := f.FileHeader
	g.check(fh.Machine == peMachines[wm.Machine], "machine "+wm.Machine, fmt.Sprintf("%#04x", fh.Machine))
	g.check(fh.Characteristics&pe.IMAGE_FILE_DLL != 0, "image is a DLL", fmt.Sprintf("characteristics %#04x", fh.Characteristics))
	g.check(fh.TimeDateStamp == 0, "no PE timestamp", fmt.Sprintf("%#x", fh.TimeDateStamp))
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	g.check(ok, "PE32+ optional header", "")
	if !ok {
		return fmt.Errorf("pe-gate: %d check(s) failed", g.failed)
	}
	for _, c := range wm.DllCharacteristics {
		g.check(oh.DllCharacteristics&peDllCharacteristics[c] != 0, "DLL characteristic "+c,
			fmt.Sprintf("%#04x", oh.DllCharacteristics))
	}

	ex, err := im.exports()
	g.check(err == nil, "export table readable", errText(err))
	if err == nil {
		g.check(ex.DLLName == wm.DLL, "export table names the DLL", ex.DLLName)
		g.check(ex.TimeDateStamp == 0, "no export timestamp", fmt.Sprintf("%#x", ex.TimeDateStamp))
		g.check(int(ex.Functions) == len(ex.Names), "every export has a name",
			fmt.Sprintf("%d addresses, %d names", ex.Functions, len(ex.Names)))
		g.check(sort.StringsAreSorted(ex.Names), "export names sorted", "")
		got := slices.Clone(ex.Names)
		sort.Strings(got)
		missing, extra := setDiff(want, got)
		g.check(len(missing) == 0, "exports: all manifest functions", strings.Join(missing, " "))
		g.check(len(extra) == 0, "exports: nothing else", strings.Join(extra, " "))
		g.check(len(ex.Forwarded) == 0, "no forwarded exports", strings.Join(ex.Forwarded, " "))
		note("exports", fmt.Sprintf("%d, the reference's public functions; its %d internal functions are not provided",
			len(ex.Names), wm.ReferenceInternalExports))
	}

	libs, err := importedDLLs(f)
	g.check(err == nil, "import table readable", errText(err))
	var bad []string
	for _, l := range libs {
		if !matchesAny(wm.AllowedImports, l) {
			bad = append(bad, l)
		}
	}
	g.check(len(libs) > 0 && len(bad) == 0, "imports only allowed DLLs", strings.Join(bad, " "))
	note("imports", strings.Join(libs, " "))

	vi, err := im.versionInfo()
	g.check(err == nil, "version resource", errText(err))
	if err == nil {
		for _, k := range sortedKeys(wm.VersionResource) {
			g.check(vi.Strings[k] == wm.VersionResource[k], "version "+k, vi.Strings[k])
		}
		if *version != "" {
			fv, err := versionWords(*version)
			g.check(err == nil && vi.FileVersion == fv && vi.ProductVersion == fv, "version numbers "+*version,
				fmt.Sprintf("file %d.%d.%d.%d", vi.FileVersion[0], vi.FileVersion[1], vi.FileVersion[2], vi.FileVersion[3]))
			g.check(vi.Strings["ProductVersion"] == *version, "version ProductVersion", vi.Strings["ProductVersion"])
		}
		var found []string
		for _, k := range sortedKeys(vi.Strings) {
			for _, w := range wm.ForbiddenResourceText {
				if strings.Contains(strings.ToLower(vi.Strings[k]), strings.ToLower(w)) {
					found = append(found, k+":"+w)
				}
			}
		}
		g.check(len(found) == 0, "version resource names no other vendor", strings.Join(found, " "))
	}

	if *implibDir != "none" {
		if *implibDir == "" {
			*implibDir = *dir
		}
		lib := filepath.Join(*implibDir, wm.ImportLibrary)
		names, err := importLibraryNames(lib)
		g.check(err == nil, "import library", lib+" "+errText(err))
		if err == nil {
			missing, extra := setDiff(want, names)
			g.check(len(missing) == 0 && len(extra) == 0, "import library: the manifest functions",
				strings.TrimSpace(strings.Join(missing, " ")+" "+strings.Join(extra, " ")))
		}
	}

	if g.failed > 0 {
		return fmt.Errorf("pe-gate: %d check(s) failed", g.failed)
	}
	fmt.Println("pe-gate: OK")
	return nil
}

// importedDLLs names the DLLs of the import table, from its symbols ("function:DLL"); debug/pe reads no library
// list of a PE file.
func importedDLLs(f *pe.File) ([]string, error) {
	syms, err := f.ImportedSymbols()
	if err != nil {
		return nil, err
	}
	var dlls []string
	for _, s := range syms {
		if i := strings.LastIndexByte(s, ':'); i >= 0 && !slices.Contains(dlls, s[i+1:]) {
			dlls = append(dlls, s[i+1:])
		}
	}
	sort.Strings(dlls)
	return dlls, nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func matchesAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(name)); ok {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// setDiff returns the names of want missing from got and the names of got that want lacks; both are sorted.
func setDiff(want, got []string) (missing, extra []string) {
	in := func(s []string, v string) bool { return slices.Contains(s, v) }
	for _, w := range want {
		if !in(got, w) {
			missing = append(missing, w)
		}
	}
	for _, v := range got {
		if !in(want, v) {
			extra = append(extra, v)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return missing, extra
}

// versionWords turns YY.MM.DD into the four numbers of a version resource.
func versionWords(v string) ([4]uint16, error) {
	var w [4]uint16
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return w, fmt.Errorf("version %q is not YY.MM.DD", v)
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return w, fmt.Errorf("version %q: %w", v, err)
		}
		w[i] = uint16(n)
	}
	return w, nil
}

// peImage reads a PE file's contents by relative virtual address.
type peImage struct {
	f    *pe.File
	data map[*pe.Section][]byte
}

func newPEImage(f *pe.File) *peImage { return &peImage{f: f, data: map[*pe.Section][]byte{}} }

// at returns the file data from rva to the end of its section.
func (im *peImage) at(rva uint32) ([]byte, error) {
	for _, s := range im.f.Sections {
		size := max(s.VirtualSize, s.Size)
		if rva < s.VirtualAddress || rva-s.VirtualAddress >= size {
			continue
		}
		b, ok := im.data[s]
		if !ok {
			var err error
			if b, err = s.Data(); err != nil {
				return nil, fmt.Errorf("section %s: %w", s.Name, err)
			}
			im.data[s] = b
		}
		off := rva - s.VirtualAddress
		if off >= uint32(len(b)) {
			return nil, fmt.Errorf("rva %#x lies past the file data of section %s", rva, s.Name)
		}
		return b[off:], nil
	}
	return nil, fmt.Errorf("rva %#x lies in no section", rva)
}

func (im *peImage) bytes(rva, n uint32) ([]byte, error) {
	b, err := im.at(rva)
	if err != nil {
		return nil, err
	}
	if uint32(len(b)) < n {
		return nil, fmt.Errorf("%d bytes at rva %#x run past their section", n, rva)
	}
	return b[:n], nil
}

func (im *peImage) cstring(rva uint32) (string, error) {
	b, err := im.at(rva)
	if err != nil {
		return "", err
	}
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return "", fmt.Errorf("string at rva %#x has no end", rva)
	}
	return string(b[:i]), nil
}

func (im *peImage) directory(i int) (pe.DataDirectory, bool) {
	oh, ok := im.f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || uint32(i) >= oh.NumberOfRvaAndSizes || oh.DataDirectory[i].VirtualAddress == 0 {
		return pe.DataDirectory{}, false
	}
	return oh.DataDirectory[i], true
}

// peExports is the export directory of a PE image.
type peExports struct {
	DLLName       string
	TimeDateStamp uint32
	Functions     uint32   // entries of the address table
	Names         []string // in the order of the name table
	Forwarded     []string // names whose address points into the export directory
}

func (im *peImage) exports() (*peExports, error) {
	dd, ok := im.directory(pe.IMAGE_DIRECTORY_ENTRY_EXPORT)
	if !ok {
		return &peExports{}, nil
	}
	d, err := im.bytes(dd.VirtualAddress, 40)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	ex := &peExports{TimeDateStamp: le.Uint32(d[4:]), Functions: le.Uint32(d[20:])}
	nNames := le.Uint32(d[24:])
	if ex.DLLName, err = im.cstring(le.Uint32(d[12:])); err != nil {
		return nil, err
	}
	funcs, err := im.bytes(le.Uint32(d[28:]), 4*ex.Functions)
	if err != nil {
		return nil, err
	}
	namePtrs, err := im.bytes(le.Uint32(d[32:]), 4*nNames)
	if err != nil {
		return nil, err
	}
	ords, err := im.bytes(le.Uint32(d[36:]), 2*nNames)
	if err != nil {
		return nil, err
	}
	for i := uint32(0); i < nNames; i++ {
		name, err := im.cstring(le.Uint32(namePtrs[4*i:]))
		if err != nil {
			return nil, err
		}
		ex.Names = append(ex.Names, name)
		ord := uint32(le.Uint16(ords[2*i:]))
		if ord >= ex.Functions {
			return nil, fmt.Errorf("export %s: ordinal index %d outside the address table", name, ord)
		}
		if rva := le.Uint32(funcs[4*ord:]); rva >= dd.VirtualAddress && rva-dd.VirtualAddress < dd.Size {
			ex.Forwarded = append(ex.Forwarded, name)
		}
	}
	return ex, nil
}

// peVersion is the version resource: the numbers of its fixed part and the strings of its string tables.
type peVersion struct {
	FileVersion    [4]uint16
	ProductVersion [4]uint16
	Strings        map[string]string
}

const rtVersion = 16

// versionInfo finds the first version resource, whatever its name and language, and reads it.
func (im *peImage) versionInfo() (*peVersion, error) {
	dd, ok := im.directory(pe.IMAGE_DIRECTORY_ENTRY_RESOURCE)
	if !ok {
		return nil, errors.New("no resource directory")
	}
	off, err := im.resourceEntry(dd.VirtualAddress, 0, rtVersion)
	if err != nil {
		return nil, err
	}
	for range 2 { // the name, then the language
		if off, err = im.resourceEntry(dd.VirtualAddress, off, -1); err != nil {
			return nil, err
		}
	}
	entry, err := im.bytes(dd.VirtualAddress+off, 16)
	if err != nil {
		return nil, err
	}
	data, err := im.bytes(binary.LittleEndian.Uint32(entry), binary.LittleEndian.Uint32(entry[4:]))
	if err != nil {
		return nil, err
	}
	return parseVersionInfo(data)
}

// resourceEntry returns the offset, in the resource section, that the entry with the given ID of the directory at
// dirOff points to; id -1 takes the first entry.
func (im *peImage) resourceEntry(base, dirOff uint32, id int) (uint32, error) {
	d, err := im.bytes(base+dirOff, 16)
	if err != nil {
		return 0, err
	}
	le := binary.LittleEndian
	n := uint32(le.Uint16(d[12:])) + uint32(le.Uint16(d[14:]))
	entries, err := im.bytes(base+dirOff+16, 8*n)
	if err != nil {
		return 0, err
	}
	for i := uint32(0); i < n; i++ {
		name, target := le.Uint32(entries[8*i:]), le.Uint32(entries[8*i+4:])
		if id >= 0 && name != uint32(id) {
			continue
		}
		return target &^ 0x80000000, nil
	}
	if id >= 0 {
		return 0, fmt.Errorf("no resource of type %d", id)
	}
	return 0, errors.New("empty resource directory")
}

// verNode is one block of a version resource: a key, a value and the blocks it holds.
type verNode struct {
	key      string
	value    []byte
	text     bool
	children []verNode
}

func align4(n int) int { return (n + 3) &^ 3 }

func parseVerNode(b []byte) (verNode, int, error) {
	if len(b) < 6 {
		return verNode{}, 0, errors.New("version block too short")
	}
	le := binary.LittleEndian
	length, valueLen, typ := int(le.Uint16(b)), int(le.Uint16(b[2:])), le.Uint16(b[4:])
	if length < 6 || length > len(b) {
		return verNode{}, 0, fmt.Errorf("version block length %d of %d bytes", length, len(b))
	}
	b = b[:length]
	n := verNode{text: typ == 1}
	off := 6
	for ; off+1 < len(b) && (b[off] != 0 || b[off+1] != 0); off += 2 {
	}
	n.key = decodeUTF16(b[6:off])
	off = align4(off + 2)
	size := valueLen
	if n.text {
		size *= 2
	}
	if off > len(b) {
		off = len(b)
	}
	size = min(size, len(b)-off)
	n.value = b[off : off+size]
	for off = align4(off + size); off < len(b); {
		c, used, err := parseVerNode(b[off:])
		if err != nil {
			return verNode{}, 0, err
		}
		n.children = append(n.children, c)
		off = align4(off + used)
	}
	return n, length, nil
}

func decodeUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	if i := slices.Index(u, 0); i >= 0 {
		u = u[:i]
	}
	return string(utf16.Decode(u))
}

func parseVersionInfo(b []byte) (*peVersion, error) {
	root, _, err := parseVerNode(b)
	if err != nil {
		return nil, err
	}
	if root.key != "VS_VERSION_INFO" || len(root.value) < 52 ||
		binary.LittleEndian.Uint32(root.value) != 0xFEEF04BD {
		return nil, errors.New("not a version resource")
	}
	le := binary.LittleEndian
	words := func(at int) [4]uint16 {
		hi, lo := le.Uint32(root.value[at:]), le.Uint32(root.value[at+4:])
		return [4]uint16{uint16(hi >> 16), uint16(hi), uint16(lo >> 16), uint16(lo)}
	}
	v := &peVersion{FileVersion: words(8), ProductVersion: words(16), Strings: map[string]string{}}
	for _, c := range root.children {
		if c.key != "StringFileInfo" {
			continue
		}
		for _, table := range c.children {
			for _, s := range table.children {
				v.Strings[s.key] = decodeUTF16(s.value)
			}
		}
	}
	return v, nil
}

// importLibraryNames returns the functions an import library imports, from the __imp_ symbols of the archive's
// first linker member; GNU and Microsoft archives start with the same member.
func importLibraryNames(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	const magic = "!<arch>\n"
	if !bytes.HasPrefix(b, []byte(magic)) || len(b) < len(magic)+60 {
		return nil, errors.New("not an archive")
	}
	hdr := b[len(magic) : len(magic)+60]
	if strings.TrimRight(string(hdr[:16]), " ") != "/" {
		return nil, errors.New("archive has no symbol table")
	}
	size, err := strconv.Atoi(strings.TrimSpace(string(hdr[48:58])))
	if err != nil || len(magic)+60+size > len(b) || size < 4 {
		return nil, errors.New("bad symbol table size")
	}
	st := b[len(magic)+60 : len(magic)+60+size]
	n := int(binary.BigEndian.Uint32(st))
	if 4+4*n > len(st) {
		return nil, errors.New("bad symbol table count")
	}
	var names []string
	for _, s := range bytes.Split(st[4+4*n:], []byte{0}) {
		if name, ok := strings.CutPrefix(string(s), "__imp_"); ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return slices.Compact(names), nil
}
