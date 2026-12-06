#ifndef _GOC_SIGNAL_H
#define _GOC_SIGNAL_H
#define SIG_DFL ((void (*)(int))0)
#define SIG_IGN ((void (*)(int))1)
#define SIGINT 2
#define SIGILL 4
#define SIGABRT 6
#define SIGFPE 8
#define SIGSEGV 11
#define SIGTERM 15
typedef void (*sighandler_t)(int);
void (*signal(int sig, void (*handler)(int)))(int);
int raise(int sig);
#endif
