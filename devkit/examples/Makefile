# Copyright 2026 Andrija Panic and the OpenVDDK contributors
# Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
# SPDX-License-Identifier: Apache-2.0
#
# Builds the examples against the kit's headers and library only.
#   make                 -> read-disk disk-info allocated-blocks async-read
#   make PKGCONFIG=1     -> the same, with the flags from lib/pkgconfig/librevddk.pc
#   make WINDOWS=1 CC=x86_64-w64-mingw32ucrt-gcc
#                        -> the same as .exe files, with the Windows kit's import
#                           library lib\vixDiskLib.lib (mingw-w64)
# The programs find the library at run time through the rpath below
# (../lib, relative to the program) or LD_LIBRARY_PATH. On Windows they find
# vixDiskLib.dll in their own folder or on PATH.

KIT     ?= ..
CC      ?= cc
CFLAGS  ?= -std=gnu11 -O2 -Wall -Wextra

ifeq ($(PKGCONFIG),1)
VIX_CFLAGS := $(shell PKG_CONFIG_PATH=$(KIT)/lib/pkgconfig pkg-config --cflags librevddk)
VIX_LIBS   := $(shell PKG_CONFIG_PATH=$(KIT)/lib/pkgconfig pkg-config --libs librevddk)
else
VIX_CFLAGS := -I$(KIT)/include
VIX_LIBS   := -L$(KIT)/lib -lvixDiskLib
endif
RPATH := -Wl,-rpath,'$$ORIGIN/../lib'
THREADS := -pthread
EXE :=

# On Windows clock_gettime and the threads come from winpthreads, linked in, so
# the programs need vixDiskLib.dll and Windows only.
ifeq ($(WINDOWS),1)
VIX_CFLAGS := -I$(KIT)/include
VIX_LIBS   := $(KIT)/lib/vixDiskLib.lib -static
RPATH      :=
THREADS    := -pthread
EXE        := .exe
endif

PROGRAMS := $(addsuffix $(EXE),read-disk disk-info allocated-blocks async-read)

all: $(PROGRAMS)

read-disk$(EXE): read-disk.c
	$(CC) $(CFLAGS) $(VIX_CFLAGS) -o $@ $< $(VIX_LIBS) $(RPATH)

disk-info$(EXE) allocated-blocks$(EXE): %$(EXE): %.c common.h
	$(CC) $(CFLAGS) $(VIX_CFLAGS) -o $@ $< $(VIX_LIBS) $(RPATH)

async-read$(EXE): async-read.c common.h
	$(CC) $(CFLAGS) $(VIX_CFLAGS) $(THREADS) -o $@ $< $(VIX_LIBS) $(RPATH)

clean:
	rm -f $(PROGRAMS)

.PHONY: all clean
