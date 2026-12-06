#ifndef _GOC_SETJMP_H
#define _GOC_SETJMP_H
typedef long jmp_buf[16];
int setjmp(jmp_buf env);
void longjmp(jmp_buf env, int val);
#endif
