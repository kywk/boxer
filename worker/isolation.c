#define _GNU_SOURCE
#include <errno.h>
#include <seccomp.h>
#include <signal.h>
#include <stdlib.h>
#include <sys/prctl.h>
#include <sys/resource.h>
#include <sys/syscall.h>
#include <unistd.h>

static void limit(int resource, rlim_t n) {
    if (setrlimit(resource, &(struct rlimit){n, n})) _exit(1);
}

void prepare(void) {
    sigset_t signals;
    if (sigemptyset(&signals) || sigprocmask(SIG_SETMASK, &signals, NULL) ||
        signal(SIGALRM, SIG_DFL) == SIG_ERR) _exit(1);
    alarm(1);
    limit(RLIMIT_CORE, 0);
    limit(RLIMIT_CPU, 1);
    limit(RLIMIT_AS, 128UL << 20);
    if (clearenv() || setenv("LANG", "C", 1) ||
        prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)) _exit(1);
    // Suppress native diagnostics, including errors before jq callbacks run.
    close(STDERR_FILENO);
}

void isolate(void) {
    static const int allowed[] = {
        SCMP_SYS(close), SCMP_SYS(brk), SCMP_SYS(mmap), SCMP_SYS(munmap),
        SCMP_SYS(mremap), SCMP_SYS(mprotect), SCMP_SYS(madvise), SCMP_SYS(futex),
        SCMP_SYS(rt_sigreturn), SCMP_SYS(exit), SCMP_SYS(exit_group)
    };
    scmp_filter_ctx ctx = seccomp_init(SCMP_ACT_ERRNO(EPERM));
    if (!ctx) _exit(1);
    for (size_t i = 0; i < sizeof allowed / sizeof *allowed; ++i)
        if (seccomp_rule_add(ctx, SCMP_ACT_ALLOW, allowed[i], 0)) _exit(1);
    if (seccomp_rule_add(ctx, SCMP_ACT_ALLOW, SCMP_SYS(write), 1,
                         SCMP_A0(SCMP_CMP_EQ, STDOUT_FILENO)) ||
        seccomp_load(ctx)) _exit(1);
    seccomp_release(ctx);
    // A successful load must also deny actual syscalls.
    if (syscall(SYS_getpid) != -1 || errno != EPERM) _exit(1);
}
