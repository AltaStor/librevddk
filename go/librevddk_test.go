// Copyright 2026 Norvitex OU (AltaStor.com)
// SPDX-License-Identifier: Apache-2.0

package librevddk

import (
	"crypto/sha1"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/vmware/govmomi/simulator"

	"github.com/AltaStor/librevddk/internal/logx"
	"github.com/AltaStor/librevddk/internal/transport"
	"github.com/AltaStor/librevddk/internal/vix"
)

// Every code the package names is the VixDiskLib code of the same name.
func TestCodeNames(t *testing.T) {
	for _, c := range []struct {
		code Code
		name string
	}{
		{ErrFail, "VIX_E_FAIL"},
		{ErrInvalidArg, "VIX_E_INVALID_ARG"},
		{ErrFileReadOnly, "VIX_E_FILE_READ_ONLY"},
		{ErrInvalidHandle, "VIX_E_INVALID_HANDLE"},
		{ErrDiskNoInit, "VIX_E_DISK_NOINIT"},
		{ErrDiskOutOfRange, "VIX_E_DISK_OUTOFRANGE"},
		{ErrDiskInvalidConn, "VIX_E_DISK_INVALID_CONNECTION"},
		{Code(65000), "VIX_E_65000"},
	} {
		if got := c.code.Name(); got != c.name {
			t.Errorf("code %d: name %s, want %s", uint16(c.code), got, c.name)
		}
	}
}

// The package's constants are the values of the library inside it: the codes, the log levels and the transports.
func TestConstantsMatchTheLibrary(t *testing.T) {
	for _, c := range []struct {
		code Code
		vix  vix.Code
	}{
		{ErrFail, vix.EFail},
		{ErrOutOfMemory, vix.EOutOfMemory},
		{ErrInvalidArg, vix.EInvalidArg},
		{ErrFileNotFound, vix.EFileNotFound},
		{ErrObjectIsBusy, vix.EObjectIsBusy},
		{ErrNotSupported, vix.ENotSupported},
		{ErrFileError, vix.EFileError},
		{ErrDiskFull, vix.EDiskFull},
		{ErrCancelled, vix.ECancelled},
		{ErrFileReadOnly, vix.EFileReadOnly},
		{ErrFileAccessError, vix.EFileAccessError},
		{ErrNotSupportedOnRemoteObject, vix.ENotSupportedOnRemoteObject},
		{ErrBufferTooSmall, vix.EBufferTooSmall},
		{ErrObjectNotFound, vix.EObjectNotFound},
		{ErrHostNotConnected, vix.EHostNotConnected},
		{ErrAuthenticationFail, vix.EAuthenticationFail},
		{ErrHostConnectionLost, vix.EHostConnectionLost},
		{ErrInvalidHandle, vix.EInvalidHandle},
		{ErrTooManyHandles, vix.ETooManyHandles},
		{ErrHostUserPermissions, vix.EHostUserPermissions},
		{ErrVMNotFound, vix.EVMNotFound},
		{ErrSnapshotNotFound, vix.ESnapshotNotFound},
		{ErrHostServerNotFound, vix.EHostServerNotFound},
		{ErrHostConnRefused, vix.EHostConnRefused},
		{ErrHostTCPSocketError, vix.EHostTCPSocketError},
		{ErrHostTCPConnLost, vix.EHostTCPConnLost},
		{ErrDiskInval, vix.EDiskInval},
		{ErrDiskNoInit, vix.EDiskNoInit},
		{ErrDiskNoIO, vix.EDiskNoIO},
		{ErrDiskOutOfRange, vix.EDiskOutOfRange},
		{ErrDiskKeyNotFound, vix.EDiskKeyNotFound},
		{ErrDiskSubsystemInit, vix.EDiskSubsystemInit},
		{ErrDiskInvalidConn, vix.EDiskInvalidConn},
		{ErrDiskNoDevice, vix.EDiskNoDevice},
		{ErrDiskCapacityMismatch, vix.EDiskCapacityMismatch},
		{ErrOperationDisabled, vix.EOperationDisabled},
		{ErrNetHTTPSSLConnect, vix.ENetHTTPSSLConnect},
		{ErrNetHTTPSSLSecurity, vix.ENetHTTPSSLSecurity},
	} {
		if uint16(c.code) != uint16(c.vix) {
			t.Errorf("%s is %d, the library's %s %d", c.code.Name(), uint16(c.code), c.vix.Name(), uint16(c.vix))
		}
	}
	if LogInfo != LogLevel(logx.Info) || LogWarning != LogLevel(logx.Warn) || LogPanic != LogLevel(logx.Panic) {
		t.Error("the log levels are not the library's")
	}
	if HotAdd != Transport(transport.HotAdd) || NBDSSL != Transport(transport.NBDSSL) || NBD != Transport(transport.NBD) {
		t.Error("the transports are not the library's")
	}
}

// An error of the core becomes an *Error with the core's code and cause, which errors.Is and CodeOf tell by its code.
func TestErrors(t *testing.T) {
	cause := errors.New("sectors 70+2 outside 64")
	err := wrap("ReadAt", vix.New(vix.EDiskOutOfRange, "Read", cause))
	var e *Error
	if !errors.As(err, &e) || e.Op != "ReadAt" || e.Code != ErrDiskOutOfRange || e.Err != cause {
		t.Fatalf("wrapped error %#v", err)
	}
	want := "librevddk: ReadAt: " + vix.EDiskOutOfRange.Text() + " (VIX_E_DISK_OUTOFRANGE): sectors 70+2 outside 64"
	if err.Error() != want {
		t.Fatalf("text %q, want %q", err.Error(), want)
	}
	if !errors.Is(err, ErrDiskOutOfRange) || errors.Is(err, ErrFail) || !errors.Is(err, cause) {
		t.Fatal("errors.Is does not tell the error by its code and cause")
	}
	for _, c := range []struct {
		err  error
		want Code
	}{
		{nil, 0},
		{err, ErrDiskOutOfRange},
		{fmt.Errorf("copy: %w", err), ErrDiskOutOfRange},
		{ErrInvalidArg, ErrInvalidArg},
		{io.ErrUnexpectedEOF, ErrFail},
	} {
		if got := CodeOf(c.err); got != c.want {
			t.Errorf("CodeOf(%v) = %d, want %d", c.err, got, c.want)
		}
	}
	if wrap("Close", nil) != nil {
		t.Fatal("no error wrapped into an error")
	}
}

// A release's Go tag names the release; a pseudo-version names its commit; nothing else is taken.
func TestModuleVersion(t *testing.T) {
	for _, c := range []struct {
		module, version, commit string
	}{
		{"v0.26.1209", "26.12.09", "v0.26.1209"},
		{"v0.27.105", "27.01.05", "v0.27.105"},
		{"v0.27.1031", "27.10.31", "v0.27.1031"},
		{"v0.0.0-20261209101112-b412b15abcde", "dev", "b412b15abcde"},
		{"v0.26.1210-0.20261209101112-b412b15abcde", "dev", "b412b15abcde"},
		{"v0.26.1332", "", ""},
		{"v0.27.0105", "", ""},
		{"v26.12.09", "", ""},
		{"(devel)", "", ""},
		{"", "", ""},
	} {
		if v, commit := moduleVersion(c.module); v != c.version || commit != c.commit {
			t.Errorf("%q: %q, %q; want %q, %q", c.module, v, commit, c.version, c.commit)
		}
	}
}

// The connection parameters go to the core as a C program passes them, with a copy of the password.
func TestConnectParams(t *testing.T) {
	pw := []byte("secret")
	p := ConnectParams{Server: "vcenter1", Port: 8443, Thumbprint: "AA:BB", User: "user1", Password: pw, VM: "vm-12",
		Transports: []Transport{NBDSSL, NBD}}
	cp, modes, err := p.coreParams("Connect")
	if err != nil {
		t.Fatal(err)
	}
	if cp.Server != "vcenter1" || cp.Port != 8443 || cp.Thumbprint != "AA:BB" || cp.User != "user1" ||
		cp.VMXSpec != "moref=vm-12" || modes != "nbdssl:nbd" {
		t.Fatalf("params %+v, transports %q", cp, modes)
	}
	cp.Password[0] = 0
	if string(pw) != "secret" || len(cp.Password) != len(pw) {
		t.Fatal("the password was not copied")
	}
	p.VM, p.Transports = "", nil
	if cp, modes, _ = p.coreParams("Connect"); cp.VMXSpec != "" || modes != "" {
		t.Fatalf("without VM and transports: spec %q, transports %q", cp.VMXSpec, modes)
	}
	for _, c := range []struct {
		name string
		edit func(*ConnectParams)
	}{
		{"no server", func(p *ConnectParams) { p.Server = "" }},
		{"a vmxSpec for VM", func(p *ConnectParams) { p.VM = "moref=vm-12" }},
		{"an unknown transport", func(p *ConnectParams) { p.Transports = []Transport{"san"} }},
		{"two transports in one", func(p *ConnectParams) { p.Transports = []Transport{"nbdssl:nbd"} }},
	} {
		q := p
		c.edit(&q)
		if _, _, err := q.coreParams("Connect"); !errors.Is(err, ErrInvalidArg) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// The transports of the build, in the default order.
func TestTransports(t *testing.T) {
	want := []Transport{HotAdd, NBDSSL, NBD}
	if runtime.GOOS == "windows" {
		want = want[1:]
	}
	if got := Transports(); !slices.Equal(got, want) {
		t.Fatalf("transports %v, want %v", got, want)
	}
}

// logRecorder keeps the library's messages.
type logRecorder struct {
	mu    sync.Mutex
	lines []string
}

func (r *logRecorder) log(l LogLevel, msg string) {
	r.mu.Lock()
	r.lines = append(r.lines, l.String()+": "+msg)
	r.mu.Unlock()
}

// has reports whether a message starts with prefix.
func (r *logRecorder) has(prefix string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.lines, func(s string) bool { return strings.HasPrefix(s, prefix) })
}

// startLibrary starts the library with a recorder of its messages and stops it at the end of the test.
func startLibrary(t *testing.T) *logRecorder {
	t.Helper()
	r := &logRecorder{}
	if err := Init(Options{Log: r.log}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Exit)
	return r
}

// Before Init and after Exit the calls that need the library answer ErrDiskNoInit, as the C interface answers.
func TestNotStarted(t *testing.T) {
	p := ConnectParams{Server: "vcenter1", VM: "vm-12"}
	check := func(when string) {
		t.Helper()
		if _, err := Connect(p); !errors.Is(err, ErrDiskNoInit) {
			t.Errorf("Connect %s: %v", when, err)
		}
		if err := PrepareForAccess(p, "test"); !errors.Is(err, ErrDiskNoInit) {
			t.Errorf("PrepareForAccess %s: %v", when, err)
		}
		if err := EndAccess(p, "test"); !errors.Is(err, ErrDiskNoInit) {
			t.Errorf("EndAccess %s: %v", when, err)
		}
		if _, _, err := Cleanup(p); !errors.Is(err, ErrDiskNoInit) {
			t.Errorf("Cleanup %s: %v", when, err)
		}
	}
	check("before Init")
	if err := Init(Options{Log: (&logRecorder{}).log}); err != nil {
		t.Fatal(err)
	}
	Exit()
	check("after Exit")
}

// Init logs the banner for a Go program, and Init again says so; the messages reach Log without a line end.
func TestInitLog(t *testing.T) {
	r := startLibrary(t)
	banner := "info: initialized for a Go program (package librevddk); available transport modes: "
	if !r.has("info: LibreVDDK ") || !r.has(banner) {
		t.Fatalf("banner not logged: %q", r.lines)
	}
	if err := Init(Options{Log: r.log}); err != nil {
		t.Fatal(err)
	}
	if !r.has("info: re-initialized for a Go program (package librevddk)") {
		t.Fatalf("second Init not logged: %q", r.lines)
	}
	for _, l := range r.lines {
		if strings.HasSuffix(l, "\n") {
			t.Fatalf("message with a line end: %q", l)
		}
	}
}

// Open refuses what it can tell is wrong before it signs in, with the codes of the C interface, and logs the failure as
// the C interface logs it.
// A connection closes once.
func TestOpenRefusals(t *testing.T) {
	r := startLibrary(t)
	conn, err := Connect(ConnectParams{Server: "host1.invalid", VM: "vm-12", Transports: []Transport{NBDSSL}})
	if err != nil {
		t.Fatal(err)
	}
	noVM, err := Connect(ConnectParams{Server: "host1.invalid", Transports: []Transport{NBDSSL}})
	if err != nil {
		t.Fatal(err)
	}
	defer noVM.Close()
	for _, c := range []struct {
		name  string
		conn  *Conn
		path  string
		flags OpenFlags
	}{
		{"no path", conn, "", 0},
		{"unknown flags", conn, "[datastore1] vm1/vm1.vmdk", 1 << 10},
		{"writing on a read-only connection", conn, "[datastore1] vm1/vm1.vmdk", OpenWrite},
		{"a connection without VM", noVM, "[datastore1] vm1/vm1.vmdk", 0},
	} {
		if d, err := c.conn.Open(c.path, c.flags); d != nil || !errors.Is(err, ErrInvalidArg) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if !r.has("warning: VixDiskLib_Open: Cannot open disk [datastore1] vm1/vm1.vmdk. Error 3 (") {
		t.Fatalf("failed Open not logged: %q", r.lines)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); !errors.Is(err, ErrDiskInvalidConn) {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := conn.Open("[datastore1] vm1/vm1.vmdk", 0); !errors.Is(err, ErrDiskInvalidConn) {
		t.Fatalf("Open on a closed connection: %v", err)
	}
}

// PrepareForAccess on a connection to an ESXi host signs in and answers ErrNotSupportedOnRemoteObject, as the C
// interface answers (D-0052), and logs the failure under the call's name.
func TestPrepareForAccessOnESXi(t *testing.T) {
	r := startLibrary(t)
	m := simulator.ESX()
	if err := m.Create(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Remove)
	m.Service.TLS = new(tls.Config)
	srv := m.Service.NewServer()
	t.Cleanup(srv.Close)
	port, err := strconv.Atoi(srv.URL.Port())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(srv.Certificate().Raw)
	p := ConnectParams{Server: srv.URL.Hostname(), Port: uint32(port), Thumbprint: fmt.Sprintf("%X", sum[:]),
		User: "user", Password: []byte("pass"), VM: "vm-12"}
	if err := PrepareForAccess(p, "test"); !errors.Is(err, ErrNotSupportedOnRemoteObject) {
		t.Fatalf("PrepareForAccess: %v", err)
	}
	if !r.has("warning: VixDiskLib_PrepareForAccess: ") {
		t.Fatalf("failure not logged: %q", r.lines)
	}
}
