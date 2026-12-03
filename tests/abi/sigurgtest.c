/*
 * Copyright 2026 Norvitex OU (AltaStor.com)
 * SPDX-License-Identifier: Apache-2.0
 */

/*
 * sigurgtest: a program's own SIGURG handler keeps receiving SIGURG after the library's Go runtime starts
 * (D-A009, CONTRACT.md section 11.2).
 *
 *   sigurgtest LIB
 *
 * The program installs a handler that counts SIGURG, loads the library, initializes it and raises SIGURG three
 * times. Each signal must reach the handler. Exit status 0 means all three did.
 * The handler may count more: the library's runtime stops its goroutines with SIGURG as well, and the program's
 * handler sees those signals too.
 */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <signal.h>
#include <stdio.h>
#include <string.h>

#include "openvix/vixdisklib_abi.h"

typedef VixError (*init_fn)(uint32_t, uint32_t, VixDiskLibGenericLogFunc *,
                            VixDiskLibGenericLogFunc *, VixDiskLibGenericLogFunc *,
                            const char *, const char *);
typedef void (*exit_fn)(void);

static volatile sig_atomic_t g_count;

/* A plain handler, without SA_SIGINFO, as older programs install one. */
static void count_urg(int sig)
{
   (void)sig;
   g_count++;
}

int main(int argc, char **argv)
{
   struct sigaction sa;
   void *lib;
   init_fn init;
   exit_fn done;
   VixError rc;
   int i;

   if (argc != 2) {
      fprintf(stderr, "usage: sigurgtest LIB\n");
      return 2;
   }

   memset(&sa, 0, sizeof sa);
   sa.sa_handler = count_urg;
   sigemptyset(&sa.sa_mask);
   sa.sa_flags = SA_RESTART;
   if (sigaction(SIGURG, &sa, NULL) != 0) {
      perror("sigurgtest: sigaction");
      return 1;
   }

   lib = dlopen(argv[1], RTLD_NOW | RTLD_LOCAL);
   if (lib == NULL) {
      fprintf(stderr, "sigurgtest: %s\n", dlerror());
      return 1;
   }
   init = (init_fn)dlsym(lib, "VixDiskLib_InitEx");
   done = (exit_fn)dlsym(lib, "VixDiskLib_Exit");
   if (init == NULL || done == NULL) {
      fprintf(stderr, "sigurgtest: VixDiskLib_InitEx or VixDiskLib_Exit not found\n");
      return 1;
   }
   rc = init(8, 0, NULL, NULL, NULL, NULL, NULL);
   if (rc != VIX_OK) {
      fprintf(stderr, "sigurgtest: VixDiskLib_InitEx returned %llu\n", (unsigned long long)rc);
      return 1;
   }

   for (i = 0; i < 3; i++)
      raise(SIGURG);
   done();

   if (g_count < 3) {
      fprintf(stderr, "sigurgtest: the program's handler saw %d of the 3 SIGURG signals it raised\n", (int)g_count);
      return 1;
   }
   printf("sigurgtest: the program's handler saw the 3 SIGURG signals it raised after InitEx");
   if (g_count > 3)
      printf(", and %d of the library's own", (int)g_count - 3);
   printf("\n");
   return 0;
}
