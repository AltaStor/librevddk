// Copyright 2026 Andrija Panic and the OpenVDDK contributors
// Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"os"
	"strings"

	"github.com/AltaStor/librevddk/internal/hotadd"
	"github.com/AltaStor/librevddk/internal/linuxdev"
)

// HotAdd is built for Linux.
const hotAddBuilt = true

// defaultJournalDir is the HotAdd journal directory unless OpenVDDK.hotadd.journalDir names another.
const defaultJournalDir = "/var/lib/openvix/hotadd"

// errHotAddNotHere: HotAdd cannot work because this machine is not a VMware
// virtual machine; Open goes on to the next listed transport, and when
// none is left the reference answers VIX_E_FAIL (NBD-0021).
var errHotAddNotHere = errors.New("HotAdd works only from a VMware virtual machine; this machine is not one")

// noHotAddAtConnect completes ConnectEx's refusal of a list whose only transport is HotAdd.
const noHotAddAtConnect = "hotadd needs a VMware virtual machine"

// onVMwareVM reports whether this machine is a VMware virtual machine, from
// the firmware's system vendor (DMI). A variable for tests.
var onVMwareVM = func() bool {
	b, err := os.ReadFile("/sys/class/dmi/id/sys_vendor")
	return err == nil && strings.Contains(string(b), "VMware")
}

// localHost is this proxy's own operating system, as HotAdd sees it.
func localHost() hotadd.LocalHost { return hotadd.SystemHost{H: linuxdev.System} }
