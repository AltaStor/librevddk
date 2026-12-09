// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/AltaStor/librevddk/internal/buildinfo"
	"github.com/AltaStor/librevddk/internal/core"
	"github.com/AltaStor/librevddk/internal/lifecycle"
	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/transport"
)

// Options configure the library for the process.
type Options struct {
	// ConfigFile is the configuration file a C program passes to VixDiskLib_InitEx, with the same keys and the same rules;
	// empty for none.
	// Writes are switched on there or in the environment, never by the program (D-A001).
	ConfigFile string

	// Log receives every message of the library, without a line end.
	// It is called from the goroutine of the call and from the library's own goroutines, also at the same time, and must
	// not call this package.
	// Nil sends the messages to the library's own log file, as a C program without callbacks has them.
	Log func(level LogLevel, msg string)
}

// LogLevel is the level of a message: the callback of VixDiskLib_InitEx a C program gets it on.
type LogLevel int

const (
	LogInfo    LogLevel = 0
	LogWarning LogLevel = 1
	LogPanic   LogLevel = 2
)

func (l LogLevel) String() string {
	switch l {
	case LogInfo:
		return "info"
	case LogWarning:
		return "warning"
	case LogPanic:
		return "panic"
	}
	return "LogLevel(" + strconv.Itoa(int(l)) + ")"
}

// Init starts the library for the process, as VixDiskLib_InitEx starts it for a C program: it reads the configuration
// file, opens the library's own log file and logs its banner.
// Init again, while the library runs, takes the new options.
// Every other function of the package but Transports and Version needs Init first.
func Init(o Options) error {
	logx.SetSink(sink(o.Log))
	if c := lifecycle.Global.Init(lifecycle.Options{Major: 8, Minor: 0, ConfigFile: o.ConfigFile, GoPackage: true}); c != 0 {
		return &Error{Op: "Init", Code: Code(c)}
	}
	return nil
}

// Exit closes every disk and connection still open and stops the library, as VixDiskLib_Exit does.
// Init may start it again.
func Exit() {
	core.ExitAll()
	lifecycle.Global.Exit()
	logx.SetSink(nil)
}

// sink delivers the library's messages to log; nil when there is no log, so they go to the library's own log file.
func sink(log func(LogLevel, string)) func(logx.Level, string) logx.Delivery {
	if log == nil {
		return nil
	}
	return func(l logx.Level, msg string) logx.Delivery {
		log(LogLevel(l), strings.TrimSuffix(msg, "\n"))
		return logx.Delivered
	}
}

func initialized() bool { return lifecycle.Global.Initialized() }

// Transport is a way to the data of a disk.
type Transport string

const (
	// HotAdd attaches the disk to the virtual machine the program runs in and reads and writes it as a local device.
	// It needs a Linux virtual machine of the same vCenter Server and a connection through vCenter.
	HotAdd Transport = "hotadd"
	// NBDSSL reads and writes the disk over the network from its ESXi host, encrypted.
	NBDSSL Transport = "nbdssl"
	// NBD is NBDSSL without encryption.
	NBD Transport = "nbd"
)

// Transports returns the transports of this build in the order Connect tries them when ConnectParams.Transports is nil:
// hotadd, nbdssl and nbd on Linux, nbdssl and nbd on Windows.
func Transports() []Transport {
	var out []Transport
	for _, m := range strings.Split(transport.ListModes(), ":") {
		if m != "" {
			out = append(out, Transport(m))
		}
	}
	return out
}

// Version returns the version of the library, such as 26.12.09: the one the Makefile stamps, or the one of the Go
// module version the program was built with; "dev" when neither is known.
func Version() string { return buildinfo.Version }

const modulePath = "github.com/AltaStor/librevddk"

// A program built with go build has no version stamped by the Makefile: the banner and the User-Agent then name
// the module version the program was built with.
func init() {
	if buildinfo.Version != "dev" {
		return
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	for _, m := range bi.Deps {
		if m.Path != modulePath {
			continue
		}
		v := m.Version
		if m.Replace != nil {
			v = m.Replace.Version
		}
		if version, commit := moduleVersion(v); commit != "" {
			buildinfo.Version, buildinfo.Commit = version, commit
		}
	}
}

var (
	releaseTag = regexp.MustCompile(`^v0\.([0-9]{2})\.([1-9][0-9]{2,3})$`)
	pseudo     = regexp.MustCompile(`[-.][0-9]{14}-([0-9a-f]{12})$`)
)

// moduleVersion maps a Go module version of the library to the library's version and the commit the banner names.
// A release v0.YY.MDD, the month and day as one number (v0.26.1209, v0.27.105), is release YY.MM.DD, named by its tag;
// a pseudo-version is "dev" at its commit.
// Any other version gives an empty commit: nothing is known.
func moduleVersion(v string) (version, commit string) {
	if m := releaseTag.FindStringSubmatch(v); m != nil {
		md, _ := strconv.Atoi(m[2])
		if month, day := md/100, md%100; month >= 1 && month <= 12 && day >= 1 && day <= 31 {
			return fmt.Sprintf("%s.%02d.%02d", m[1], month, day), v
		}
	}
	if m := pseudo.FindStringSubmatch(v); m != nil {
		return "dev", m[1]
	}
	return "", ""
}
