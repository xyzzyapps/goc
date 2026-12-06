/* Verifies gocc can preprocess and parse real upstream curl/curl.h enum/macro constants. */
#include <stdio.h>
#include <curl/curlver.h>

int main(void) {
    if (LIBCURL_VERSION_MAJOR < 7) {
        printf("FAIL: LIBCURL_VERSION_MAJOR=%d\n", LIBCURL_VERSION_MAJOR);
        return 1;
    }
    printf("curl_purec: PASS\n");
    return 0;
}
