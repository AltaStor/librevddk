// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"strings"
	"testing"

	"github.com/AltaStor/librevddk/internal/transport"
	"github.com/AltaStor/librevddk/internal/vix"
)

// notHereText is the reason a HotAdd that cannot run on this machine gives in the log.
const notHereText = "HotAdd is not part of the Windows build of LibreVDDK"

// The Windows build answers as a Linux machine outside vSphere answers, on every machine, a VMware virtual machine
// included (D-A007 point 4): it offers nbdssl:nbd, refuses a list whose only transport is hotadd at ConnectEx,
// connects a list with a network transport after hotadd, and moves a write on from HotAdd.
func TestWindowsTransports(t *testing.T) {
	saved, savedVM := checkHotAddProxy, onVMwareVM
	defer func() { checkHotAddProxy, onVMwareVM = saved, savedVM }()
	checkHotAddProxy = func(*Connection) error { t.Error("the HotAdd proxy check ran"); return nil }
	onVMwareVM = func() bool { return true }

	if got := transport.ListModes(); got != "nbdssl:nbd" {
		t.Errorf("ListTransportModes %q, want nbdssl:nbd", got)
	}
	if ms, _, err := ParseModes("", false); err != nil || modeWords(ms) != "nbdssl nbd" {
		t.Errorf("no list: %q, %v", modeWords(ms), err)
	}
	h, err := Connect(connectParams(), true, "", "hotadd")
	if h != 0 || vix.ToCode(err) != vix.EInvalidArg || !strings.Contains(err.Error(), "No transport modes available to access disks") {
		t.Errorf("hotadd alone: handle %d, err %v, want VIX_E_INVALID_ARG", h, err)
	}
	for _, list := range []string{"hotadd:nbdssl:nbd", "nbdssl:nbd", "nbd"} {
		h, err := Connect(connectParams(), true, "", list)
		if err != nil || h == 0 {
			t.Errorf("%s: handle %d, err %v", list, h, err)
			continue
		}
		if err := Disconnect(h); err != nil {
			t.Fatalf("%s: disconnect: %v", list, err)
		}
	}
	hot, ssl := transport.HotAdd, transport.NBDSSL
	if !writeMovesOn(hot, errHotAddNotHere, []transport.Mode{hot, ssl}, []transport.Mode{ssl}) {
		t.Error("a write with hotadd:nbdssl does not move on to NBDSSL")
	}
}

// Cleanup has no journal to read on Windows and answers that nothing was cleaned and nothing remains.
func TestWindowsCleanup(t *testing.T) {
	cleaned, remaining, err := Cleanup(connectParams())
	if cleaned != 0 || remaining != 0 || err != nil {
		t.Errorf("Cleanup: %d cleaned, %d remaining, %v", cleaned, remaining, err)
	}
}
