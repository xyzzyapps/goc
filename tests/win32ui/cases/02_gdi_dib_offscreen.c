/* Headless Win32 GDI offscreen DIB framebuffer pixel readback test. */
#include <stdio.h>
#include <stdint.h>

typedef struct {
    uint32_t biSize;
    int32_t biWidth;
    int32_t biHeight;
    uint16_t biPlanes;
    uint16_t biBitCount;
    uint32_t biCompression;
    uint32_t biSizeImage;
    int32_t biXPelsPerMeter;
    int32_t biYPelsPerMeter;
    uint32_t biClrUsed;
    uint32_t biClrImportant;
} BITMAPINFOHEADER;

typedef struct {
    BITMAPINFOHEADER bmiHeader;
    uint32_t bmiColors[1];
} BITMAPINFO;

extern void *CreateCompatibleDC(void *hdc);
extern int DeleteDC(void *hdc);
extern void *CreateDIBSection(void *hdc, const BITMAPINFO *pbmi, uint32_t usage,
                              void **ppvBits, void *hSection, uint32_t offset);
extern void *SelectObject(void *hdc, void *h);
extern int DeleteObject(void *ho);
extern uint32_t GetPixel(void *hdc, int x, int y);
extern uint32_t SetPixel(void *hdc, int x, int y, uint32_t color);

int main(void) {
    if (sizeof(BITMAPINFOHEADER) != 40) {
        printf("FAIL: sizeof(BITMAPINFOHEADER)=%zu want 40\n", sizeof(BITMAPINFOHEADER));
        return 1;
    }

    void *memdc = CreateCompatibleDC(NULL);
    if (!memdc) {
        printf("FAIL: CreateCompatibleDC\n");
        return 2;
    }

    BITMAPINFO bmi = { 0 };
    bmi.bmiHeader.biSize = 40;
    bmi.bmiHeader.biWidth = 16;
    bmi.bmiHeader.biHeight = -16; /* top-down DIB */
    bmi.bmiHeader.biPlanes = 1;
    bmi.bmiHeader.biBitCount = 32;
    bmi.bmiHeader.biCompression = 0; /* BI_RGB */

    void *bits = NULL;
    void *hbmp = CreateDIBSection(memdc, &bmi, 0 /* DIB_RGB_COLORS */, &bits, NULL, 0);
    if (!hbmp || !bits) {
        printf("FAIL: CreateDIBSection\n");
        DeleteDC(memdc);
        return 3;
    }

    void *old = SelectObject(memdc, hbmp);

    /* Write directly into 32-bit BGRA DIB memory at (3, 2): R=0x12, G=0x34, B=0x56 */
    uint32_t *px = (uint32_t *)bits;
    px[2 * 16 + 3] = 0x00123456u; /* 0x00RRGGBB in top-down 32bpp BI_RGB */

    /* Read back via GDI GetPixel (returns COLORREF 0x00BBGGRR) */
    uint32_t got = GetPixel(memdc, 3, 2);
    uint32_t want = 0x00563412u; /* R=0x12, G=0x34, B=0x56 */

    /* Also test SetPixel -> DIB memory readback at (5, 4) */
    SetPixel(memdc, 5, 4, 0x00112233u); /* R=0x33, G=0x22, B=0x11 */
    uint32_t mempx = px[4 * 16 + 5] & 0x00FFFFFFu;

    SelectObject(memdc, old);
    DeleteObject(hbmp);
    DeleteDC(memdc);

    if (got != want) {
        printf("FAIL: GetPixel got=0x%08x want=0x%08x\n", got, want);
        return 4;
    }
    if (mempx != 0x00332211u) {
        printf("FAIL: SetPixel->DIB got=0x%08x want=0x00332211\n", mempx);
        return 5;
    }
    printf("02_gdi_dib_offscreen: PASS\n");
    return 0;
}
