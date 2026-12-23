// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"

	"github.com/AltaStor/librevddk/internal/transport"
)

const mib = 2048 // sectors

// wrongCBT is a VM whose changed block tracking lost data: vCenter's map of its disk names the first MiB only.
type wrongCBT struct {
	*simulator.VirtualMachine
	asked atomic.Int32
}

func (vm *wrongCBT) QueryChangedDiskAreas(_ *simulator.Context, req *types.QueryChangedDiskAreas) soap.HasFault {
	vm.asked.Add(1)
	return &methods.QueryChangedDiskAreasBody{Res: &types.QueryChangedDiskAreasResponse{Returnval: types.DiskChangeInfo{
		StartOffset: req.StartOffset, Length: 1 << 40,
		ChangedArea: []types.DiskChangeExtent{{Start: 0, Length: 1 << 20}},
	}}}
}

// Without the host's map every query reports its whole range, cut at the end of the disk. vCenter's map comes from
// changed block tracking, which can miss data, so it is never asked (D-A012).
func TestQueryAllocatedWithoutHostMap(t *testing.T) {
	m := simulator.VPX()
	p := simParams(t, m)
	vm := &wrongCBT{VirtualMachine: m.Map().Any("VirtualMachine").(*simulator.VirtualMachine)}
	m.Map().Put(vm)
	c := &Connection{params: p}
	defer c.logout()

	for _, d := range []struct {
		name  string
		disk  *Disk
		lines int // the reason is logged once per handle, by the query that met the failure
	}{
		{"HotAdd, no NFC ticket", &Disk{mode: transport.HotAdd}, 1},
		{"NBDSSL, a query failed before", &Disk{mode: transport.NBDSSL, nbd: &nbdDisk{}, alloc: allocation{nfcOff: true}}, 0},
	} {
		t.Run(d.name, func(t *testing.T) {
			d.disk.conn, d.disk.vm, d.disk.path, d.disk.sectors = c, vm.Self.Value, "[ds] t/t.vmdk", 100*mib+8
			h, err := disks.Add(d.disk)
			if err != nil {
				t.Fatal(err)
			}
			defer disks.Remove(h)
			logged := captureLevels(t)

			for _, q := range []struct {
				name                string
				start, count, chunk uint64
				want                []Block
			}{
				{"from the start", 0, 64 * mib, 128, []Block{{0, 64 * mib}}},
				{"past the area vCenter names", 32 * mib, 32 * mib, mib, []Block{{32 * mib, 32 * mib}}},
				{"across the end of the disk", 64 * mib, 64 * mib, mib, []Block{{64 * mib, 36*mib + 8}}},
				{"after the end of the disk", 128 * mib, mib, mib, nil},
			} {
				got, err := QueryAllocated(h, q.start, q.count, q.chunk)
				if err != nil || !reflect.DeepEqual(got, q.want) {
					t.Errorf("%s: got %v, %v; want %v", q.name, got, err, q.want)
				}
			}
			if n := vm.asked.Load(); n != 0 {
				t.Errorf("vCenter's changed-block map was asked for %d time(s)", n)
			}
			lines := 0
			for _, l := range *logged {
				if strings.Contains(l.text, "the ESXi host's allocation map is not available over NFC (") &&
					strings.HasSuffix(l.text, "); every range is reported as allocated") {
					lines++
				}
			}
			if lines != d.lines {
				t.Errorf("%d lines give the reason, want %d: %v", lines, d.lines, *logged)
			}
		})
	}
}
