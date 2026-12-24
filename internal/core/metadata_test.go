// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"encoding/binary"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AltaStor/librevddk/internal/nfc"
	"github.com/AltaStor/librevddk/internal/transport"
	"github.com/AltaStor/librevddk/internal/vix"
	"github.com/AltaStor/librevddk/internal/vmdk"
)

// The metadata of a snapshot point is the union of its chain's "ddb."
// entries, the point's own entries first; the disk signature comes from an
// MBR's first sector, as the reference reports it (D-0034, measured on the
// fixture and on throwaway GPT and MBR disks).
func TestBuildMetadata(t *testing.T) {
	top := `version=1
CID=036164c5
parentCID=1ce16639
createType="vmfsSparse"
parentFileNameHint="f-000001.vmdk"
RW 33554432 VMFSSPARSE "f-000002-delta.vmdk"
ddb.deletable = "true"
ddb.longContentID = "09b77874a90e179f14e48acf036164c5"
`
	mid := delta1Desc + "ddb.longContentID = \"1111\"\nddb.deletable = \"false\"\n"
	base := baseDesc + "ddb.longContentID = \"97c741b3da031e41d19deba130d7ce21\"\nddb.toolsVersion = \"13322\"\n"
	files := reader(map[string]string{
		"[ds] vm/f.vmdk":        base,
		"[ds] vm/f-000001.vmdk": mid,
		"[ds] vm/f-000002.vmdk": top,
	})
	sector := func(sig uint32, mark bool) func([]byte) error {
		return func(b []byte) error {
			for i := range b {
				b[i] = 0x5a
			}
			binary.LittleEndian.PutUint32(b[440:444], sig)
			if mark {
				b[510], b[511] = 0x55, 0xAA
			} else {
				b[510], b[511] = 0x12, 0x34
			}
			return nil
		}
	}
	vals, err := buildMetadata("[ds] vm/f-000002.vmdk", files, sector(1184003377, true))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"adapterType":        "buslogic",
		"deletable":          "true",
		"disksignature":      "1184003377",
		"geometry.cylinders": "33288",
		"geometry.heads":     "16",
		"geometry.sectors":   "63",
		"longContentID":      "09b77874a90e179f14e48acf036164c5",
		"toolsVersion":       "13322",
		"uuid":               "60 00 C2 9f 06 73 ad b3-ce 96 63 77 db e3 c8 d6",
	}
	if !reflect.DeepEqual(vals, want) {
		t.Fatalf("metadata = %v\nwant %v", vals, want)
	}
	// A GPT disk's protective MBR, or an MBR with signature 0: "0".
	if vals, _ := buildMetadata("[ds] vm/f.vmdk", files, sector(0, true)); vals["disksignature"] != "0" {
		t.Fatalf("signature 0 with the boot mark: %q", vals["disksignature"])
	}
	// No boot mark (an empty or random first sector): no key.
	if vals, _ := buildMetadata("[ds] vm/f.vmdk", files, sector(7, false)); func() bool { _, ok := vals["disksignature"]; return ok }() {
		t.Fatal("disksignature reported without the MBR boot mark")
	}
	// An unreadable descriptor in the chain is an error, not a shorter list.
	if _, err := buildMetadata("[ds] vm/f-000002.vmdk", reader(map[string]string{"[ds] vm/f-000002.vmdk": top}), sector(0, false)); err == nil {
		t.Fatal("missing parent descriptor accepted")
	}
}

// The keys are written sorted by byte value, each with a NUL, the list
// ended by one more NUL: the reference's 170 bytes for the fixture's disk.
func TestMetadataKeyList(t *testing.T) {
	keys := []string{"virtualHWVersion", "uuid", "toolsVersion", "toolsInstallType", "thinProvisioned", "longContentID",
		"geometry.sectors", "geometry.heads", "geometry.cylinders", "disksignature", "deletable", "adapterType"}
	sort.Strings(keys)
	var b []byte
	for _, k := range keys {
		b = append(append(b, k...), 0)
	}
	b = append(b, 0)
	if len(b) != 170 || keys[0] != "adapterType" || keys[len(keys)-1] != "virtualHWVersion" {
		t.Fatalf("%d bytes, first %q, last %q", len(b), keys[0], keys[len(keys)-1])
	}
}

// An SEsparse delta (VMFS 6 snapshots) carries "grain" in its descriptor;
// the reference leaves it out of the HotAdd list (NBD-0015). A "grain" in
// another kind of descriptor is kept.
func TestMetadataLeavesOutSESparseGrain(t *testing.T) {
	se := `version=1
CID=2b0c1a11
parentCID=1ce16639
createType="seSparse"
parentFileNameHint="f.vmdk"
RW 33554432 SESPARSE "f-000001-sesparse.vmdk"
ddb.grain = "8"
ddb.longContentID = "29f98007c3ced8137df66609cf3da184"
`
	files := reader(map[string]string{
		"[ds] vm/f.vmdk":        baseDesc + "ddb.grain = \"7\"\n",
		"[ds] vm/f-000001.vmdk": se,
	})
	noSig := func(b []byte) error { return nil }
	vals, err := buildMetadata("[ds] vm/f-000001.vmdk", files, noSig)
	if err != nil {
		t.Fatal(err)
	}
	if vals["grain"] != "7" || vals["longContentID"] != "29f98007c3ced8137df66609cf3da184" {
		t.Fatalf("grain %q longContentID %q: the SEsparse delta's grain must be left out, the base's kept", vals["grain"], vals["longContentID"])
	}
}

// fakeKeys plays the host's side of the descriptor key requests of an NFC session: links holds each link's own keys
// and values, the top link first, as the host lists them and answers from them (NET-A004).
type fakeKeys struct {
	links  []map[string]string
	asked  []string         // every key asked for, and "*" for the list
	refuse map[string]error // the answer to a key, instead of its value
	err    error            // the session's error once it ended
}

func (f *fakeKeys) DDBGet(_ uint64, key string) (string, bool, error) {
	f.asked = append(f.asked, key)
	if f.err != nil {
		return "", false, f.err
	}
	if err := f.refuse[key]; err != nil {
		return "", false, err
	}
	for _, l := range f.links {
		if v, ok := l[key]; ok {
			return v, v != "", nil
		}
	}
	return "", false, nil
}

func (f *fakeKeys) DDBKeys(uint64) ([]string, error) {
	f.asked = append(f.asked, "*")
	if f.err != nil {
		return nil, f.err
	}
	var keys []string
	for _, l := range f.links {
		own := make([]string, 0, len(l))
		for k := range l {
			own = append(own, k)
		}
		sort.Strings(own)
		keys = append(keys, own...)
	}
	return keys, nil
}

// chainKeys is the chain of a base disk with two SEsparse deltas, as the lab's host listed it (NET-A004).
func chainKeys() *fakeKeys {
	return &fakeKeys{links: []map[string]string{
		{"grain": "8", "longContentID": "aaaa"},
		{"grain": "8", "longContentID": "bbbb"},
		{"adapterType": "buslogic", "deletable": "true", "geometry.cylinders": "1305", "geometry.heads": "255",
			"geometry.sectors": "63", "longContentID": "cccc", "uuid": "60 00 C2 9a a6 a4 0e a8-71 40 a2 cd da 5a be 61"},
	}}
}

// Over NBD and NBDSSL GetInfo comes from the host's answers to eight descriptor keys: a delta reports the adapter
// type, the geometry and the UUID of its base, as one link, with vSphere's capacity (D-A013).
func TestNBDInfoFromHostKeys(t *testing.T) {
	f := chainKeys()
	in, err := nbdInfo("[ds] t/t.vmdk", 20971520, f.DDBGet7)
	if err != nil {
		t.Fatal(err)
	}
	want := Info{Sectors: 20971520, AdapterType: vmdk.AdapterBusLogic, NumLinks: 1, LogicalSector: 512, PhysicalSector: 512,
		PhysGeo: [3]uint32{1305, 255, 63}, UUID: "60 00 C2 9a a6 a4 0e a8-71 40 a2 cd da 5a be 61", HasUUID: true}
	if in != want {
		t.Fatalf("info = %+v\nwant   %+v", in, want)
	}
	if !reflect.DeepEqual(f.asked, infoKeys) {
		t.Fatalf("asked %v, want %v", f.asked, infoKeys)
	}

	// A BIOS geometry, when the disk has one.
	f.links[2]["geometry.biosCylinders"], f.links[2]["geometry.biosHeads"], f.links[2]["geometry.biosSectors"] = "1024", "255", "63"
	if in, _ = nbdInfo("[ds] t/t.vmdk", 1, f.DDBGet7); in.BiosGeo != [3]uint32{1024, 255, 63} {
		t.Fatalf("BIOS geometry %v", in.BiosGeo)
	}

	// A disk that sets none of the keys: unknown adapter, no geometry, no UUID.
	in, err = nbdInfo("[ds] t/t.vmdk", 8, (&fakeKeys{}).DDBGet7)
	if err != nil || in != (Info{Sectors: 8, AdapterType: vmdk.AdapterUnknown, NumLinks: 1, LogicalSector: 512, PhysicalSector: 512}) {
		t.Fatalf("no keys: %+v, %v", in, err)
	}
}

// DDBGet7 is DDBGet of handle 7.
func (f *fakeKeys) DDBGet7(key string) (string, bool, error) { return f.DDBGet(7, key) }

// A key the host refuses stays unknown and the open goes on; a session that fails ends the open.
func TestNBDInfoRefusedKeyAndLostSession(t *testing.T) {
	logged := captureLevels(t)
	f := chainKeys()
	f.refuse = map[string]error{"uuid": nfc.ErrRefused}
	in, err := nbdInfo("[ds] t/t.vmdk", 8, f.DDBGet7)
	if err != nil || in.HasUUID || in.AdapterType != vmdk.AdapterBusLogic || in.PhysGeo != [3]uint32{1305, 255, 63} {
		t.Fatalf("refused uuid: %+v, %v", in, err)
	}
	warned := false
	for _, l := range *logged {
		warned = warned || strings.Contains(l.text, "[ds] t/t.vmdk: the host refused the descriptor key uuid")
	}
	if !warned {
		t.Fatalf("no warning for the refused key: %v", *logged)
	}

	lost := errors.New("connection reset")
	f = chainKeys()
	f.refuse = map[string]error{"geometry.heads": lost}
	if _, err := nbdInfo("[ds] t/t.vmdk", 8, f.DDBGet7); !errors.Is(err, lost) || !strings.Contains(err.Error(), "geometry.heads") {
		t.Fatalf("lost session: %v", err)
	}
	if got := f.asked[len(f.asked)-1]; got != "geometry.heads" {
		t.Fatalf("asked on after the failure: %v", f.asked)
	}
}

// hostKeysNBD registers a handle open over NBDSSL whose descriptor keys f answers; with w the handle is open for
// writing over that session.
func hostKeysNBD(t *testing.T, f *fakeKeys, w *fakeWriter) uint64 {
	t.Helper()
	n := &nbdDisk{keys: f, handle: 7}
	if w != nil {
		n.w = &nbdWrite{s: w, handle: 7}
	}
	c := &Connection{disks: map[uint64]*Disk{}}
	h, err := disks.Add(&Disk{conn: c, mode: transport.NBDSSL, path: "[ds] t/t.vmdk", nbd: n, sectors: 64 << 11, opened: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { disks.Remove(h) })
	return h
}

// Over NBD and NBDSSL the metadata calls ask the host: the list is each link's own keys, the top link first, with
// the repeats and no disk signature, as the reference lists it (NBD-0003, NET-A004), and a value is the nearest
// link's.
func TestNBDMetadataFromHost(t *testing.T) {
	f := chainKeys()
	h := hostKeysNBD(t, f, nil)
	list, err := MetadataKeys(h)
	if err != nil {
		t.Fatal(err)
	}
	want := "grain\x00longContentID\x00grain\x00longContentID\x00adapterType\x00deletable\x00geometry.cylinders\x00" +
		"geometry.heads\x00geometry.sectors\x00longContentID\x00uuid\x00\x00"
	if string(list) != want {
		t.Fatalf("keys = %q\nwant   %q", list, want)
	}
	for key, want := range map[string]string{"longContentID": "aaaa", "grain": "8", "adapterType": "buslogic"} {
		if v, err := ReadMetadata(h, key); err != nil || v != want {
			t.Fatalf("%s = %q, %v; want %q", key, v, err, want)
		}
	}
	// Each call asks the host, so a value that changed while the disk is open is answered as it is now.
	f.links[0]["longContentID"] = "dddd"
	if v, _ := ReadMetadata(h, "longContentID"); v != "dddd" {
		t.Fatalf("longContentID after a change = %q", v)
	}

	// No such key, a key set to nothing and a key no disk can have: 16052, the last without asking the host.
	asked := len(f.asked)
	f.links[0]["empty"] = ""
	for _, key := range []string{"openvddk.no.such.key", "empty", "disksignature", "", strings.Repeat("k", 1025)} {
		if _, err := ReadMetadata(h, key); vix.ToCode(err) != vix.EDiskKeyNotFound {
			t.Fatalf("key %.20q: %v, want 16052", key, err)
		}
	}
	if got := len(f.asked) - asked; got != 3 {
		t.Fatalf("%d requests for five keys, want 3: %v", got, f.asked[asked:])
	}
}

// A disk without descriptor keys lists nothing: one zero byte.
func TestNBDMetadataNoKeys(t *testing.T) {
	h := hostKeysNBD(t, &fakeKeys{}, nil)
	if list, err := MetadataKeys(h); err != nil || string(list) != "\x00" {
		t.Fatalf("keys = %q, %v", list, err)
	}
}

// When the host cannot be asked the call fails with 1 and says why, and the next call asks again.
func TestNBDMetadataHostFailure(t *testing.T) {
	logged := captureLevels(t)
	f := chainKeys()
	h := hostKeysNBD(t, f, nil)
	f.err = nfc.ErrSessionEnded
	if _, err := MetadataKeys(h); vix.ToCode(err) != vix.EFail || !errors.Is(err, nfc.ErrSessionEnded) {
		t.Fatalf("keys: %v, want 1", err)
	}
	if _, err := ReadMetadata(h, "uuid"); vix.ToCode(err) != vix.EFail {
		t.Fatalf("value: %v, want 1", err)
	}
	warned := 0
	for _, l := range *logged {
		if strings.Contains(l.text, "metadata not available from the ESXi host") {
			warned++
		}
	}
	if warned != 2 {
		t.Fatalf("%d warnings, want 2: %v", warned, *logged)
	}
	f.err = nil
	if v, err := ReadMetadata(h, "adapterType"); err != nil || v != "buslogic" {
		t.Fatalf("after the failure: %q, %v", v, err)
	}
}

// On a disk open for writing the metadata calls use the write session: they answer after the writes accepted before
// them, and 1 once the host has ended the session after a refused write (D-A002).
func TestNBDMetadataOnWritableHandle(t *testing.T) {
	f, w := chainKeys(), &fakeWriter{}
	h := hostKeysNBD(t, f, w)
	if err := write(h, 0, 8); err != nil {
		t.Fatal(err)
	}
	if v, err := ReadMetadata(h, "adapterType"); err != nil || v != "buslogic" {
		t.Fatalf("after a write: %q, %v", v, err)
	}
	if list, err := MetadataKeys(h); err != nil || len(list) == 0 {
		t.Fatalf("keys after a write: %q, %v", list, err)
	}

	w.failNext = noSpace
	if err := write(h, 8, 8); err == nil {
		t.Fatal("the refused write succeeded")
	}
	asked := len(f.asked)
	if _, err := ReadMetadata(h, "adapterType"); vix.ToCode(err) != vix.EFail || !errors.Is(err, errSessionEnded) {
		t.Fatalf("after the host ended the session: %v, want 1", err)
	}
	if len(f.asked) != asked {
		t.Fatalf("asked the ended session: %v", f.asked[asked:])
	}
}
