/* Offline libcurl FFI + ABI test against real libcurl DLL.
 * Exercises curl_version(), curl_url() RFC 3986 URL parser, curl_easy_escape/unescape,
 * curl_slist, and variadic curl_easy_setopt() with CURLOPT_WRITEFUNCTION callback! */
#include <stdio.h>
#include <stddef.h>
#include <string.h>

typedef void CURL;
typedef void CURLU;
struct curl_slist {
    char *data;
    struct curl_slist *next;
};

/* Standard libcurl constants (stable ABI since curl 7.62+) */
#define CURLUPART_URL    0
#define CURLUPART_SCHEME 1
#define CURLUPART_HOST   5
#define CURLUPART_PORT   6
#define CURLUPART_PATH   7
#define CURLUPART_QUERY  8

#define CURLOPT_WRITEDATA     10001
#define CURLOPT_URL           10002
#define CURLOPT_WRITEFUNCTION 20011

extern const char *curl_version(void);
extern CURL *curl_easy_init(void);
extern void curl_easy_cleanup(CURL *curl);
extern int curl_easy_setopt(CURL *curl, int option, ...);
extern char *curl_easy_escape(CURL *curl, const char *str, int len);
extern char *curl_easy_unescape(CURL *curl, const char *str, int inlen, int *outlen);
extern void curl_free(void *p);
extern struct curl_slist *curl_slist_append(struct curl_slist *list, const char *str);
extern void curl_slist_free_all(struct curl_slist *list);

extern CURLU *curl_url(void);
extern void curl_url_cleanup(CURLU *handle);
extern int curl_url_set(CURLU *handle, int what, const char *part, unsigned int flags);
extern int curl_url_get(CURLU *handle, int what, char **part, unsigned int flags);

static size_t dummy_write_cb(char *ptr, size_t size, size_t nmemb, void *userdata) {
    (void)ptr; (void)userdata;
    return size * nmemb;
}

int main(void) {
    const char *ver = curl_version();
    if (!ver || strncmp(ver, "libcurl/", 8) != 0) {
        printf("FAIL: curl_version=%s\n", ver ? ver : "(null)");
        return 1;
    }

    /* 1. Offline RFC 3986 URL parser API */
    CURLU *u = curl_url();
    if (!u) { printf("FAIL: curl_url\n"); return 2; }
    int rc = curl_url_set(u, CURLUPART_URL, "https://example.com:8443/api/v1?q=hello%20world", 0);
    if (rc != 0) { printf("FAIL: curl_url_set=%d\n", rc); curl_url_cleanup(u); return 3; }

    char *scheme = NULL, *host = NULL, *port = NULL, *path = NULL, *query = NULL;
    curl_url_get(u, CURLUPART_SCHEME, &scheme, 0);
    curl_url_get(u, CURLUPART_HOST, &host, 0);
    curl_url_get(u, CURLUPART_PORT, &port, 0);
    curl_url_get(u, CURLUPART_PATH, &path, 0);
    curl_url_get(u, CURLUPART_QUERY, &query, 0);

    int url_ok = scheme && strcmp(scheme, "https") == 0 &&
                 host && strcmp(host, "example.com") == 0 &&
                 port && strcmp(port, "8443") == 0 &&
                 path && strcmp(path, "/api/v1") == 0 &&
                 query && strcmp(query, "q=hello%20world") == 0;
    curl_free(scheme); curl_free(host); curl_free(port); curl_free(path); curl_free(query);
    curl_url_cleanup(u);
    if (!url_ok) { printf("FAIL: url parse mismatch\n"); return 4; }

    /* 2. Easy handle, variadic setopt (function pointer + string), escape/unescape, slist */
    CURL *eh = curl_easy_init();
    if (!eh) { printf("FAIL: curl_easy_init\n"); return 5; }
    if (curl_easy_setopt(eh, CURLOPT_URL, "https://example.com/") != 0 ||
        curl_easy_setopt(eh, CURLOPT_WRITEFUNCTION, dummy_write_cb) != 0 ||
        curl_easy_setopt(eh, CURLOPT_WRITEDATA, NULL) != 0) {
        printf("FAIL: curl_easy_setopt\n");
        curl_easy_cleanup(eh);
        return 6;
    }

    char *esc = curl_easy_escape(eh, "a b+c/d", 0);
    if (!esc || strcmp(esc, "a%20b%2Bc%2Fd") != 0) {
        printf("FAIL: curl_easy_escape=%s\n", esc ? esc : "(null)");
        if (esc) curl_free(esc);
        curl_easy_cleanup(eh);
        return 7;
    }
    int outlen = 0;
    char *unesc = curl_easy_unescape(eh, esc, 0, &outlen);
    int esc_ok = unesc && outlen == 7 && strcmp(unesc, "a b+c/d") == 0;
    curl_free(esc);
    if (unesc) curl_free(unesc);
    curl_easy_cleanup(eh);
    if (!esc_ok) { printf("FAIL: curl_easy_unescape\n"); return 8; }

    struct curl_slist *hdrs = NULL;
    hdrs = curl_slist_append(hdrs, "Accept: application/json");
    hdrs = curl_slist_append(hdrs, "X-Compiler: gocc");
    int slist_ok = hdrs && hdrs->next &&
                   strcmp(hdrs->data, "Accept: application/json") == 0 &&
                   strcmp(hdrs->next->data, "X-Compiler: gocc") == 0;
    curl_slist_free_all(hdrs);
    if (!slist_ok) { printf("FAIL: curl_slist\n"); return 9; }

    printf("curl_ffi: PASS\n");
    return 0;
}
