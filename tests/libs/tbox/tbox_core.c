/* Smoke test verifying tbox version & prefix headers parse cleanly. */
#include <stdio.h>
#include "tbox/prefix/version.h"

int main(void) {
    if (TB_VERSION_MAJOR < 1) {
        printf("FAIL: TB_VERSION_MAJOR\n");
        return 1;
    }
    printf("tbox_core: PASS\n");
    return 0;
}
