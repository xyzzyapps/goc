// DEFINE: GREETING=42
// CHECK: value=42
// CHECK-REGEX: sum=[0-9]+
// CHECK-NOT: ERROR
#include <stdio.h>

int main(void) {
    printf("value=%d sum=%d\n", GREETING, 10 + 20);
    return 0;
}
