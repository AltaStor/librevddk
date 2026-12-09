# Copyright 2026 Andrija Panic and the OpenVDDK contributors
# Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
# SPDX-License-Identifier: Apache-2.0
#
# Build and verification entry points. Run inside the pinned build
# container: tools/container/run.sh make <target>
#
#   make check         the pre-commit gate (no proprietary inputs)
#   make lib           build/lib/libvixDiskLib.so.8.0.3 + links
#   make abi-gate      ELF/ABI gate against abi/vddk-8.0.3
#   make conformance   offline C conformance run of the candidate, compared
#                      with the recorded reference transcript
#   make differential  live run against reference and candidate, compared
#                      (needs OPENVIX_REF_DIR; private, never in public CI)
#   make repro         two clean builds must be byte-identical
#   make fuzz          every fuzz target for FUZZTIME (default 60s) each
#   make go-package    the Go package tested with cgo off, and vetted for Windows (D-A011)
#   make admin         build/bin/librevddk-admin (recovery utility, diagnostic bundle)
#   make sbom          build/sbom.spdx.json: SPDX 2.3 SBOM of the library and
#                      librevddk-admin (fails on a module without a reviewed license)
#   make runtime
#                      runtime kit: library, admin program, user guide (§127);
#                      make evalkit is its old name
#   make devkit
#                      developer kit: the runtime kit plus headers, guide, examples
#                      and pkg-config file (CONTRACT.md §129)
#
# The Windows library is built in its own container (D-A007):
# tools/container/run.sh --win64 make <target>
#
#   make check-windows build/windows/vixDiskLib.dll and vixDiskLib.lib, go vet
#                      with cgo for Windows, the PE gate and the layout probe
#   make repro-windows two clean builds of the DLL must be byte-identical
#   make nbdkit-windows
#                      build/windows/nbdkit: nbdkit and its VDDK plugin for the
#                      Windows tests (OPENVIX_SOURCES_DIR holds the tarballs)
#   make runtime-windows, make devkit-windows
#                      the Windows runtime and developer kits (zip), after the
#                      Windows gate and repro

SHELL       := /bin/bash
.SHELLFLAGS := -euo pipefail -c
MODULE      := github.com/AltaStor/librevddk
GENERATION  := abi/vddk-8.0.3
SONAME      := libvixDiskLib.so.8.0.3
OUT         ?= build
LIBDIR      := $(OUT)/lib
BINDIR      := $(OUT)/bin
# The build version is the date of the source in the form YY.MM.DD, such as 26.11.25 (CONTRACT.md §86).
# The VERSION file is its only source; make VERSION=... on the command line overrides it for one build.
VERSION     := $(strip $(shell cat $(CURDIR)/VERSION 2>/dev/null))
ifeq ($(shell echo '$(VERSION)' | grep -xE '[0-9]{2}\.(0[1-9]|1[0-2])\.(0[1-9]|[12][0-9]|3[01])'),)
$(error VERSION must hold the build version in the form YY.MM.DD, such as 26.11.25, not "$(VERSION)")
endif
COMMIT     ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo uncommitted)$(shell git diff --quiet HEAD 2>/dev/null || echo -dirty)

export GOAMD64     := v1
export CGO_ENABLED := 1
export GOFLAGS     := -trimpath -buildvcs=false -tags=netgo,osusergo

EXTLDFLAGS := -Wl,-soname,$(SONAME) \
              -Wl,--version-script=$(CURDIR)/cabi/libvixDiskLib.map \
              -Wl,-z,relro -Wl,-z,now -Wl,-z,noexecstack
LDFLAGS    := -buildid= \
              -X $(MODULE)/internal/buildinfo.Version=$(VERSION) \
              -X $(MODULE)/internal/buildinfo.Commit=$(COMMIT) \
              -extldflags '$(EXTLDFLAGS)'

CFLAGS_TEST := -std=gnu11 -O2 -g -Wall -Wextra -Werror -Iinclude

LIB_SOURCES := $(shell find cabi internal include -type f) go.mod

.PHONY: all check devkit lib vet vet-windows check-windows lib-windows vet-windows-cgo pe-gate repro-windows \
        windows-tests nbdkit-windows runtime-windows devkit-windows env-report-windows fmt-check test race go-package fuzz-smoke fuzz admin trace abi-gate conformance fork-test signal-test cabi-guard FORCE \
        differential reference-transcript ref-elf-facts layout ledger \
        ledger-check repro env-report clean vixcopy consumer-selftest runtime evalkit compat-header compat-build sbom headers

all: lib

check: headers fmt-check vet vet-windows cabi-guard test race go-package lib abi-gate fork-test signal-test layout conformance vixcopy admin trace \
       ledger-check sbom \
       compat-header compat-build

# ---- library ---------------------------------------------------------------

lib: $(LIBDIR)/$(SONAME)

# The library embeds VERSION and COMMIT; a change of either (a commit, a
# dirty tree) must rebuild it even when no source changed.
$(OUT)/stamp.txt: FORCE
	@mkdir -p $(OUT)
	@echo "$(VERSION) $(COMMIT)" | cmp -s - $@ 2>/dev/null || echo "$(VERSION) $(COMMIT)" > $@

FORCE:

$(LIBDIR)/$(SONAME): $(LIB_SOURCES) Makefile $(BINDIR)/ovxtool $(OUT)/stamp.txt
	@mkdir -p $(LIBDIR) $(OUT)/tmp
	go build -buildmode=c-shared -ldflags "$(LDFLAGS)" -o $(OUT)/tmp/$(SONAME) ./cabi
	$(BINDIR)/ovxtool defer-go-init $(OUT)/tmp/$(SONAME)
	install -m 0755 $(OUT)/tmp/$(SONAME) $@
	ln -sfn $(SONAME) $(LIBDIR)/libvixDiskLib.so.8
	ln -sfn libvixDiskLib.so.8 $(LIBDIR)/libvixDiskLib.so
	@sha256sum $@

# ---- Go checks -------------------------------------------------------------

fmt-check:
	@out=$$(gofmt -l cabi cmd go internal tools tests/gohost); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

# The Go code of the Windows build (D-A007). Without the cross toolchain cgo is off, which leaves out cabi;
# librevddk-admin is built for Linux only.
vet-windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...

test:
	go test ./...

race:
	go test -race ./cmd/... ./go/... ./internal/... ./tools/...

# The Go package in go/ (D-A011) is for programs built without cgo: its tests run with cgo off, and it is vetted for
# Windows.
go-package:
	CGO_ENABLED=0 go test -count=1 ./go/...
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./go/...

fuzz-smoke:
	go test ./internal/config -run '^$$' -fuzz FuzzParse -fuzztime 20s

# Every fuzz target for FUZZTIME each (CONTRACT.md §75); failing inputs are
# kept under testdata/fuzz and replayed by `make test`.
FUZZTIME ?= 60s
fuzz:
	tools/fuzz.sh $(FUZZTIME)

# ---- tools -----------------------------------------------------------------

# The administrative program (CONTRACT.md §104, §105): static, so it runs on any
# worker whatever its C library.
admin: $(BINDIR)/librevddk-admin

$(BINDIR)/librevddk-admin: $(shell find cmd internal -name '*.go') go.mod $(OUT)/stamp.txt
	@mkdir -p $(BINDIR)
	CGO_ENABLED=0 go build -ldflags "-buildid= -X $(MODULE)/internal/buildinfo.Version=$(VERSION) -X $(MODULE)/internal/buildinfo.Commit=$(COMMIT)" -o $@ ./cmd/librevddk-admin
	@sha256sum $@

$(BINDIR)/ovxtool: $(shell find tools/ovxtool internal/vix -type f) go.mod
	@mkdir -p $(BINDIR)
	go build -o $@ ./tools/ovxtool

sbom: lib admin $(BINDIR)/ovxtool
	SOURCE_DATE_EPOCH=$$(git log -1 --format=%ct 2>/dev/null || echo 0) \
	  $(BINDIR)/ovxtool sbom -version $(VERSION) -commit $(COMMIT) $(LIBDIR)/$(SONAME) $(BINDIR)/librevddk-admin > $(OUT)/sbom.spdx.json
	@echo "sbom: $(OUT)/sbom.spdx.json"

$(BINDIR)/conformance: tests/abi/conformance.c include/openvix/vixdisklib_abi.h
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ $< -ldl

$(BINDIR)/forktest: tests/abi/forktest.c include/openvix/vixdisklib_abi.h
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ $< -ldl

$(BINDIR)/sigurgtest: tests/abi/sigurgtest.c include/openvix/vixdisklib_abi.h
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ $< -ldl

# A Go program that links the library by SONAME, as a backup tool written in Go does (D-A009).
$(BINDIR)/gohost: tests/gohost/main.go tests/gohost/log.c tests/gohost/go.mod include/vixDiskLib.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	cd tests/gohost && CGO_LDFLAGS="-L$(abspath $(LIBDIR))" go build -o $(abspath $(BINDIR))/gohost .

# Consumer for library swap tests: linked by SONAME like a real consumer.
$(BINDIR)/vixcopy: tests/consumer/vixcopy.c tests/consumer/sha256.c tests/consumer/sha256.h \
                   include/openvix/vixdisklib_abi.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ tests/consumer/vixcopy.c tests/consumer/sha256.c \
	  -L$(LIBDIR) -l:$(SONAME) -ldl -lpthread

# Several disks over one connection, read in parallel (a worker's pattern).
$(BINDIR)/vixmulti: tests/consumer/vixmulti.c tests/consumer/sha256.c tests/consumer/sha256.h \
                    include/openvix/vixdisklib_abi.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ tests/consumer/vixmulti.c tests/consumer/sha256.c \
	  -L$(LIBDIR) -l:$(SONAME) -ldl -lpthread

# Many open/read/close cycles in one process (A12 endurance test).
$(BINDIR)/vixcycles: tests/consumer/vixcycles.c tests/consumer/sha256.c tests/consumer/sha256.h                    include/openvix/vixdisklib_abi.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ tests/consumer/vixcycles.c tests/consumer/sha256.c 	  -L$(LIBDIR) -l:$(SONAME) -ldl -lpthread

# Metadata calls of one disk, printed for comparison (D-0034).
$(BINDIR)/vixmeta: tests/consumer/vixmeta.c include/openvix/vixdisklib_abi.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ tests/consumer/vixmeta.c -L$(LIBDIR) -l:$(SONAME) -ldl

# Disk-changing functions against a throwaway disk (catalogue A15b).
$(BINDIR)/vixfuncs: tests/consumer/vixfuncs.c include/openvix/vixdisklib_abi.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ tests/consumer/vixfuncs.c -L$(LIBDIR) -l:$(SONAME) -ldl

# Call tracer (CONTRACT.md §77): a VixDiskLib with the reference's SONAME and
# versions that records its consumer's calls and forwards them to the real
# library named by VIXTRACE_REAL; `ovxtool tracediff` compares two traces.
trace: $(OUT)/trace/lib64/$(SONAME)

# Optional pass-throughs for the reference's three further internal exports,
# which its own transport plugin needs under the tracer. They live outside
# the public tree (D-0054); without the file the tracer forwards the 43
# public functions only.
TRACE_EXTRA := $(wildcard tools/private/trace/vixtrace-extra.c)

$(OUT)/trace/lib64/$(SONAME): tests/trace/vixtrace.c include/openvix/vixdisklib_abi.h cabi/libvixDiskLib.map $(TRACE_EXTRA)
	@mkdir -p $(OUT)/trace/lib64
	@# The library's version map plus the functions named by the JUMP lines of
	@# TRACE_EXTRA, if there is one, in the VIXDISKLIB_6.0 node as in the reference.
	sed -n 's/^JUMP(\([A-Za-z0-9_]*\),.*/    \1;/p' /dev/null $(TRACE_EXTRA) > $(OUT)/trace/extra.syms
	sed -e '/^VIXDISKLIB_6.0 {/,/^}/{' -e '/^  global:$$/r $(OUT)/trace/extra.syms' -e '}' \
	  cabi/libvixDiskLib.map > $(OUT)/trace/vixtrace.map
	gcc $(CFLAGS_TEST) -fPIC -shared -o $@ $< $(TRACE_EXTRA) -Wl,-soname,$(SONAME) \
	  -Wl,--version-script=$(CURDIR)/$(OUT)/trace/vixtrace.map -ldl -lpthread
	ln -sfn $(SONAME) $(OUT)/trace/lib64/libvixDiskLib.so.8
	ln -sfn libvixDiskLib.so.8 $(OUT)/trace/lib64/libvixDiskLib.so

vixcopy: $(BINDIR)/vixcopy $(BINDIR)/vixmulti $(BINDIR)/vixcycles $(BINDIR)/vixfuncs $(BINDIR)/vixmeta
	gcc $(CFLAGS_TEST) -o $(BINDIR)/sha256_test tests/consumer/sha256_test.c tests/consumer/sha256.c -ldl -lpthread
	$(BINDIR)/sha256_test
	OPENVIX_SHA256=builtin $(BINDIR)/sha256_test

# Self-test of the swap tooling against the reference in local-file mode
# (private: needs OPENVIX_REF_DIR). See tests/consumer/selftest.sh.
consumer-selftest: $(BINDIR)/vixcopy lib
	@test -n "$${OPENVIX_REF_DIR:-}" || { echo "OPENVIX_REF_DIR not set"; exit 2; }
	tests/consumer/selftest.sh "$$OPENVIX_REF_DIR" $(CURDIR)/$(BINDIR)/vixcopy \
	  $(CURDIR)/$(LIBDIR)/$(SONAME) $(OUT)/consumer-selftest

$(BINDIR)/layout_probe: tests/abi/layout_probe.c include/openvix/vixdisklib_abi.h
	@mkdir -p $(BINDIR)
	gcc $(CFLAGS_TEST) -o $@ $<

# ---- ABI -------------------------------------------------------------------

abi-gate: lib $(BINDIR)/ovxtool
	$(BINDIR)/ovxtool abi-gate -manifest $(GENERATION)/manifest.json \
	  -reference $(GENERATION)/reference-elf.json -libdir $(LIBDIR)

layout: $(BINDIR)/layout_probe $(BINDIR)/ovxtool
	$(BINDIR)/layout_probe > $(OUT)/layout.candidate.json
	$(BINDIR)/ovxtool layout-check -expected $(GENERATION)/layout.json $(OUT)/layout.candidate.json

# Public: candidate against the recorded reference transcript.
# Every Go export called from C must start the Go runtime first: each
# //export ovx_go_* in cabi/exports.go needs its guard macro in cabi/shim.c
# (CONTRACT.md section 11.1).
cabi-guard:
	@mkdir -p $(OUT)
	@sed -n 's|^//export \(ovx_go_[a-z_]*\)$$|\1|p' cabi/exports.go | sort > $(OUT)/cabi-exports.txt
	@sed -n 's|^#define \(ovx_go_[a-z_]*\)(\.\.\.) *OVX_GUARD(.*|\1|p' cabi/shim.c | sort > $(OUT)/cabi-guards.txt
	@if ! cmp -s $(OUT)/cabi-exports.txt $(OUT)/cabi-guards.txt; then \
	  echo "cabi-guard: Go exports and runtime-start guards differ (< exports, > guards):"; \
	  diff $(OUT)/cabi-exports.txt $(OUT)/cabi-guards.txt; exit 1; fi
	@echo "cabi-guard: $$(wc -l < $(OUT)/cabi-exports.txt) Go exports, all guarded"

# Load, fork, initialize in the child (nbdkit's order): must not hang.
fork-test: lib $(BINDIR)/forktest
	$(BINDIR)/forktest $(CURDIR)/$(LIBDIR)/$(SONAME)

# The program's own SIGURG handler, of C or of its own Go runtime, keeps working once the library's runtime starts
# (D-A009). A Go program hangs in its garbage collector when it does not; the time limit turns that into a failure.
signal-test: lib $(BINDIR)/sigurgtest $(BINDIR)/gohost
	timeout 60 $(BINDIR)/sigurgtest $(abspath $(LIBDIR))/$(SONAME)
	LD_LIBRARY_PATH=$(abspath $(LIBDIR)) timeout 120 $(BINDIR)/gohost

conformance: lib $(BINDIR)/conformance $(BINDIR)/ovxtool
	@rm -rf $(OUT)/conformance && mkdir -p $(OUT)/conformance
	cd $(OUT)/conformance && $(CURDIR)/$(BINDIR)/conformance \
	  -lib $(CURDIR)/$(LIBDIR)/$(SONAME) > candidate.txt
	$(BINDIR)/ovxtool conform-diff -expect $(GENERATION)/differential-expectations.json \
	  $(GENERATION)/reference-transcript.txt $(OUT)/conformance/candidate.txt

# Private: live reference run (OPENVIX_REF_DIR), compared with the candidate.
differential: lib $(BINDIR)/conformance $(BINDIR)/ovxtool
	@test -n "$${OPENVIX_REF_DIR:-}" || { echo "OPENVIX_REF_DIR not set"; exit 2; }
	@rm -rf $(OUT)/differential && mkdir -p $(OUT)/differential
	cd $(OUT)/differential && LD_LIBRARY_PATH=$$OPENVIX_REF_DIR/lib64 \
	  $(CURDIR)/$(BINDIR)/conformance -lib $$OPENVIX_REF_DIR/lib64/$(SONAME) \
	  -libdir $$OPENVIX_REF_DIR -workdir ref-work > reference.txt
	cd $(OUT)/differential && $(CURDIR)/$(BINDIR)/conformance \
	  -lib $(CURDIR)/$(LIBDIR)/$(SONAME) -workdir cand-work > candidate.txt
	$(BINDIR)/ovxtool conform-diff -expect $(GENERATION)/differential-expectations.json \
	  $(OUT)/differential/reference.txt $(OUT)/differential/candidate.txt

# Private: refresh the recorded transcript. Reference message text is
# replaced by a placeholder so no reference wording enters the repository.
reference-transcript: differential
	sed -E 's/info\.text="([^"\\]|\\.)*"/info.text=<omitted>/' \
	  $(OUT)/differential/reference.txt > $(GENERATION)/reference-transcript.txt

# Private: the reference's ELF facts. The public file lists only the
# manifest's functions among the exports and counts the others (D-0054);
# the full facts are kept outside the public tree, when that directory exists.
ref-elf-facts: $(BINDIR)/ovxtool
	@test -n "$${OPENVIX_REF_DIR:-}" || { echo "OPENVIX_REF_DIR not set"; exit 2; }
	$(BINDIR)/ovxtool elf-facts -manifest $(GENERATION)/manifest.json \
	  $$OPENVIX_REF_DIR/lib64/$(SONAME) > $(GENERATION)/reference-elf.json
	if [ -d tools/private ]; then mkdir -p tools/private/$(GENERATION) && \
	  $(BINDIR)/ovxtool elf-facts $$OPENVIX_REF_DIR/lib64/$(SONAME) > tools/private/$(GENERATION)/reference-elf.json; fi

# ---- ledger ----------------------------------------------------------------

ledger: $(BINDIR)/ovxtool
	$(BINDIR)/ovxtool ledger -manifest $(GENERATION)/manifest.json > COMPATIBILITY.md

ledger-check: $(BINDIR)/ovxtool
	$(BINDIR)/ovxtool ledger -manifest $(GENERATION)/manifest.json | diff -u COMPATIBILITY.md -

# ---- licence headers (D-0043) -----------------------------------------------

# Every source file carries the copyright and licence lines.
headers:
	tools/stamp-headers.sh --check

# ---- source-compatibility header (D-0038) -----------------------------------

# include/vixDiskLib.h is generated from the library's error table; it must
# be current.
compat-header: $(BINDIR)/ovxtool
	$(BINDIR)/ovxtool compat-header -abi include/openvix/vixdisklib_abi.h | diff -u include/vixDiskLib.h -

# A program written the usual VixDiskLib way builds against it, and every
# code it defines has a description in the library.
$(BINDIR)/compat_build: tests/consumer/compat_build.c include/vixDiskLib.h include/openvix/vixdisklib_abi.h $(LIBDIR)/$(SONAME)
	@mkdir -p $(BINDIR)
	sed -n 's/^#define \(VIX_E_[A-Z0-9_]*\) .*/CODE(\1)/p' include/vixDiskLib.h > $(BINDIR)/compat_codes.inc
	gcc $(CFLAGS_TEST) -I$(BINDIR) -o $@ tests/consumer/compat_build.c -L$(LIBDIR) -l:$(SONAME) -ldl

compat-build: $(BINDIR)/compat_build
	LD_LIBRARY_PATH=$(LIBDIR) $(BINDIR)/compat_build

# ---- Windows library (D-A007) -------------------------------------------------

# The Go code is built as an archive, and the DLL is linked from it with cabi/vixDiskLib.def as its only list of
# exports; a Go DLL would also export the bridge functions. The link flags are those of Go's own DLL link, and
# libgcc is linked statically, so the DLL imports only DLLs that are part of Windows.
# The image base is fixed, as the linker would otherwise derive it from the output path, and so are the names of
# the import library's members.
WIN_GEN     := abi/vddk-8.0.3-win64
WIN_CROSS   := x86_64-w64-mingw32ucrt-
WIN_DIR     := $(OUT)/windows
WIN_TMP     := $(OUT)/tmp/windows
WIN_DLL     := $(WIN_DIR)/vixDiskLib.dll
WIN_IMPLIB  := $(WIN_DIR)/vixDiskLib.lib
WIN_GO      := GOOS=windows GOARCH=amd64 CC=$(WIN_CROSS)gcc
WIN_LDFLAGS := -m64 -shared -mconsole -static-libgcc \
               -Wl,--nxcompat -Wl,--dynamicbase -Wl,--high-entropy-va -Wl,--no-insert-timestamp \
               -Wl,--image-base=0x180000000 \
               -Wl,--major-os-version=6 -Wl,--minor-os-version=1 \
               -Wl,--major-subsystem-version=6 -Wl,--minor-subsystem-version=1
WIN_LIBS    := -Wl,--start-group -lmingwex -lmingw32 -Wl,--end-group -lkernel32

check-windows: vet-windows-cgo lib-windows pe-gate windows-tests

lib-windows: $(WIN_DLL) $(WIN_IMPLIB)

vet-windows-cgo:
	$(WIN_GO) go vet ./...

$(WIN_DLL): $(LIB_SOURCES) cabi/vixDiskLib.def cabi/vixDiskLib.rc Makefile $(OUT)/stamp.txt
	@mkdir -p $(WIN_DIR) $(WIN_TMP)
	$(WIN_GO) go build -buildmode=c-archive -ldflags "-buildid= \
	  -X $(MODULE)/internal/buildinfo.Version=$(VERSION) -X $(MODULE)/internal/buildinfo.Commit=$(COMMIT)" \
	  -o $(WIN_TMP)/vixdisklib.a ./cabi
	@# The version resource's numbers, without leading zeros: 26.12.08 is 26,12,8,0.
	{ echo "#define OVX_VERSION_BIN $$(echo $(VERSION) | awk -F. '{ printf "%d,%d,%d,0", $$1, $$2, $$3 }')"; \
	  echo '#define OVX_VERSION_STR "$(VERSION)"'; echo '#define OVX_COMMIT_STR "$(COMMIT)"'; } > $(WIN_TMP)/version.h
	$(WIN_CROSS)windres -I$(WIN_TMP) -O coff -o $(WIN_TMP)/version.o cabi/vixDiskLib.rc
	$(WIN_CROSS)gcc $(WIN_LDFLAGS) -o $(WIN_TMP)/vixDiskLib.dll cabi/vixDiskLib.def \
	  -Wl,--whole-archive $(WIN_TMP)/vixdisklib.a -Wl,--no-whole-archive $(WIN_TMP)/version.o $(WIN_LIBS)
	install -m 0755 $(WIN_TMP)/vixDiskLib.dll $@
	@sha256sum $@

$(WIN_IMPLIB): cabi/vixDiskLib.def
	@mkdir -p $(WIN_DIR)
	cd $(WIN_DIR) && $(WIN_CROSS)dlltool -d $(CURDIR)/$< -D vixDiskLib.dll -l vixDiskLib.lib
	@sha256sum $@

pe-gate: lib-windows $(BINDIR)/ovxtool
	$(BINDIR)/ovxtool pe-gate -manifest $(WIN_GEN)/manifest.json -dir $(WIN_DIR) -version $(VERSION)

# Test programs for a Windows host. The layout probe is built against this project's declarations, and its output
# must equal abi/vddk-8.0.3-win64/layout.json. winload loads the DLL, calls it from several threads and frees it.
# compat_build is linked with the import library, as a consumer is. conformance loads the library it is given;
# vixcopy and vixmulti are linked with the import library and run the DLL next to them, with threads from
# mingw-w64's winpthreads linked in.
WIN_CONSUMERS := $(WIN_DIR)/conformance.exe $(WIN_DIR)/vixcopy.exe $(WIN_DIR)/vixmulti.exe
windows-tests: $(WIN_DIR)/layout_probe.exe $(WIN_DIR)/winload.exe $(WIN_DIR)/compat_build.exe $(WIN_CONSUMERS)

$(WIN_DIR)/conformance.exe: tests/abi/conformance.c tests/winport.h include/openvix/vixdisklib_abi.h
	@mkdir -p $(WIN_DIR)
	$(WIN_CROSS)gcc $(CFLAGS_TEST) -Wl,--no-insert-timestamp -o $@ $<

$(WIN_DIR)/vixcopy.exe $(WIN_DIR)/vixmulti.exe: $(WIN_DIR)/%.exe: tests/consumer/%.c tests/consumer/sha256.c \
                                                tests/consumer/sha256.h tests/winport.h \
                                                include/openvix/vixdisklib_abi.h $(WIN_IMPLIB)
	@mkdir -p $(WIN_DIR)
	$(WIN_CROSS)gcc $(CFLAGS_TEST) -static -Wl,--no-insert-timestamp -o $@ $< tests/consumer/sha256.c \
	  $(WIN_IMPLIB) -lpthread

$(WIN_DIR)/layout_probe.exe: tests/abi/layout_probe.c include/openvix/vixdisklib_abi.h
	@mkdir -p $(WIN_DIR)
	$(WIN_CROSS)gcc $(CFLAGS_TEST) -Wl,--no-insert-timestamp -o $@ $<

$(WIN_DIR)/winload.exe: tests/abi/winload.c include/openvix/vixdisklib_abi.h
	@mkdir -p $(WIN_DIR)
	$(WIN_CROSS)gcc $(CFLAGS_TEST) -Wl,--no-insert-timestamp -o $@ $<

$(WIN_DIR)/compat_build.exe: tests/consumer/compat_build.c include/vixDiskLib.h include/openvix/vixdisklib_abi.h \
                             $(WIN_IMPLIB)
	@mkdir -p $(WIN_TMP)
	sed -n 's/^#define \(VIX_E_[A-Z0-9_]*\) .*/CODE(\1)/p' include/vixDiskLib.h > $(WIN_TMP)/compat_codes.inc
	$(WIN_CROSS)gcc $(CFLAGS_TEST) -I$(WIN_TMP) -Wl,--no-insert-timestamp -o $@ tests/consumer/compat_build.c \
	  $(WIN_IMPLIB)

# nbdkit with its VDDK plugin for a Windows host, from the source tarballs that OPENVIX_SOURCES_DIR names.
nbdkit-windows:
	tests/nbdkit/build-windows.sh /sources $(WIN_DIR)/nbdkit

# ---- Windows kits (D-A007, §127, §129) ------------------------------------------

runtime-windows: check-windows repro-windows env-report-windows $(BINDIR)/ovxtool
	tools/kits-windows.sh $(OUT) $(VERSION) $(COMMIT) runtime

devkit-windows: check-windows repro-windows env-report-windows $(BINDIR)/ovxtool
	tools/kits-windows.sh $(OUT) $(VERSION) $(COMMIT) devkit

env-report-windows:
	@mkdir -p $(OUT)
	@{ echo "image=$${OPENVIX_BUILDER_IMAGE:-unknown}"; go version; $(WIN_CROSS)gcc --version | sed -n 1p; \
	   $(WIN_CROSS)ld --version | sed -n 1p; echo "mingw-w64 $$(dpkg-query -W -f '$${Version}' mingw-w64-ucrt64-dev)"; \
	   dpkg-query -W | LC_ALL=C sort | sha256sum | sed 's/^/dpkg-manifest-sha256=/'; } \
	   | tee $(OUT)/env-report-windows.txt

repro-windows:
	rm -rf $(OUT)/repro-win-a $(OUT)/repro-win-b
	GOCACHE=$$(mktemp -d) $(MAKE) --no-print-directory lib-windows OUT=$(OUT)/repro-win-a
	GOCACHE=$$(mktemp -d) $(MAKE) --no-print-directory lib-windows OUT=$(OUT)/repro-win-b
	cmp $(OUT)/repro-win-a/windows/vixDiskLib.dll $(OUT)/repro-win-b/windows/vixDiskLib.dll
	cmp $(OUT)/repro-win-a/windows/vixDiskLib.lib $(OUT)/repro-win-b/windows/vixDiskLib.lib
	@echo "repro-windows: identical $$(sha256sum $(OUT)/repro-win-a/windows/vixDiskLib.dll | cut -d' ' -f1)"

# ---- reproducibility ---------------------------------------------------------

repro:
	rm -rf $(OUT)/repro-a $(OUT)/repro-b
	GOCACHE=$$(mktemp -d) $(MAKE) --no-print-directory lib OUT=$(OUT)/repro-a
	GOCACHE=$$(mktemp -d) $(MAKE) --no-print-directory lib OUT=$(OUT)/repro-b
	cmp $(OUT)/repro-a/lib/$(SONAME) $(OUT)/repro-b/lib/$(SONAME)
	@echo "repro: identical $$(sha256sum $(OUT)/repro-a/lib/$(SONAME) | cut -d' ' -f1)"

# ---- runtime kit (§127) ------------------------------------------------------


runtime: check repro env-report admin
	tools/runtime.sh $(OUT) $(VERSION) $(COMMIT)

evalkit: runtime

# ---- developer kit (§129) ----------------------------------------------------

devkit: check repro env-report admin
	tools/devkit.sh $(OUT) $(VERSION) $(COMMIT)

env-report:
	@mkdir -p $(OUT)
	@# sed -n 1p, not head -1: head exits early, and the writer's SIGPIPE fails
	@# the recipe under pipefail now and then.
	@{ echo "image=$${OPENVIX_BUILDER_IMAGE:-unknown}"; go version; gcc --version | sed -n 1p; \
	   ld --version | sed -n 1p; ldd --version | sed -n 1p; rpm -qa | LC_ALL=C sort | sha256sum | sed 's/^/rpm-manifest-sha256=/'; } \
	   | tee $(OUT)/env-report.txt

clean:
	rm -rf $(OUT)
