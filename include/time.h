// time.h — time/types
#ifndef TIME_H
#define TIME_H

typedef long time_t;
typedef long clock_t;
#define CLOCKS_PER_SEC 1000

struct tm {
    int tm_sec;
    int tm_min;
    int tm_hour;
    int tm_mday;
    int tm_mon;
    int tm_year;
    int tm_wday;
    int tm_yday;
    int tm_isdst;
};

extern time_t time(time_t *t);
extern clock_t clock(void);
extern double difftime(time_t t1, time_t t0);
extern struct tm *localtime(const time_t *t);
extern struct tm *gmtime(const time_t *t);
extern time_t mktime(struct tm *tm);
extern char *asctime(const struct tm *tm);
extern char *ctime(const time_t *t);

#endif
