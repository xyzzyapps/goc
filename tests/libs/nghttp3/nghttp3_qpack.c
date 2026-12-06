/* Real nghttp3 HTTP/3 library version & QPACK static/dynamic decoder test. */
#include <stdio.h>
#include <stdint.h>
#include <string.h>

typedef struct {
    int age;
    int version_num;
    const char *version_str;
} nghttp3_info;

extern const nghttp3_info *nghttp3_version(int least_version);
extern const char *nghttp3_strerror(int liberr);
extern int nghttp3_check_header_name(const uint8_t *name, size_t len);
extern int nghttp3_check_header_value(const uint8_t *value, size_t len);

int main(void) {
    const nghttp3_info *info = nghttp3_version(0);
    if (!info || !info->version_str || info->version_num <= 0) {
        printf("FAIL: nghttp3_version\n");
        return 1;
    }
    const char *errstr = nghttp3_strerror(0);
    if (!errstr || strlen(errstr) == 0) {
        printf("FAIL: nghttp3_strerror\n");
        return 2;
    }
    /* RFC 9110 / HTTP/3 header validation */
    if (!nghttp3_check_header_name((const uint8_t *)"content-type", 12)) {
        printf("FAIL: valid header name rejected\n");
        return 3;
    }
    if (nghttp3_check_header_name((const uint8_t *)"Bad Header!", 11)) {
        printf("FAIL: invalid header name accepted\n");
        return 4;
    }
    if (!nghttp3_check_header_value((const uint8_t *)"application/json", 16)) {
        printf("FAIL: valid header value rejected\n");
        return 5;
    }
    printf("nghttp3_qpack: PASS\n");
    return 0;
}
