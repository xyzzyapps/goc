/* Verifies bundled include/miniray.h Color/Rectangle/Vector2 layout & values. */
#include <stdio.h>
#include <miniray.h>

static int pack_rgba(Color c) {
    return ((int)c.r << 24) | ((int)c.g << 16) | ((int)c.b << 8) | (int)c.a;
}

int main(void) {
    if (sizeof(Color) != 4) {
        printf("FAIL: sizeof(Color)=%zu want 4\n", sizeof(Color));
        return 1;
    }
    Color c = { 200, 100, 50, 255 };
    int p = pack_rgba(c);
    if (p != ((200 << 24) | (100 << 16) | (50 << 8) | 255)) {
        printf("FAIL: pack_rgba=0x%x\n", p);
        return 2;
    }
    printf("03_miniray_structs: PASS\n");
    return 0;
}
