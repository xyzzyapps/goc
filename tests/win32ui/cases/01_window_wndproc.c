/* Headless Win32 window + WndProc callback + SendMessage/PeekMessage test.
 * Verifies user32.dll calling directly back into a gocc-compiled WndProc! */
#include <stdio.h>
#include <stdint.h>

typedef struct {
    uint32_t cbSize;
    uint32_t style;
    void *lpfnWndProc;
    int32_t cbClsExtra;
    int32_t cbWndExtra;
    void *hInstance;
    void *hIcon;
    void *hCursor;
    void *hbrBackground;
    const char *lpszMenuName;
    const char *lpszClassName;
    void *hIconSm;
} WNDCLASSEXA;

typedef struct {
    void *hwnd;
    uint32_t message;
    uint64_t wParam;
    int64_t lParam;
    uint32_t time;
    int32_t pt_x;
    int32_t pt_y;
} MSG;

extern void *GetModuleHandleA(const char *name);
extern uint16_t RegisterClassExA(const WNDCLASSEXA *wc);
extern int UnregisterClassA(const char *cls, void *hInst);
extern void *CreateWindowExA(uint32_t exStyle, const char *cls, const char *title,
                             uint32_t style, int x, int y, int w, int h,
                             void *parent, void *menu, void *hInst, void *param);
extern int DestroyWindow(void *hwnd);
extern int64_t DefWindowProcA(void *hwnd, uint32_t msg, uint64_t wp, int64_t lp);
extern int64_t SendMessageA(void *hwnd, uint32_t msg, uint64_t wp, int64_t lp);
extern int PostMessageA(void *hwnd, uint32_t msg, uint64_t wp, int64_t lp);
extern int PeekMessageA(MSG *msg, void *hwnd, uint32_t fMin, uint32_t fMax, uint32_t rem);
extern int TranslateMessage(const MSG *msg);
extern int64_t DispatchMessageA(const MSG *msg);

static int g_custom_hits = 0;
static int64_t g_posted_sum = 0;

static int64_t test_wndproc(void *hwnd, uint32_t msg, uint64_t wp, int64_t lp) {
    if (msg == 0x0407u /* WM_USER + 7 */) {
        g_custom_hits++;
        return (int64_t)(wp * 3ULL) + lp;
    }
    if (msg == 0x0408u /* WM_USER + 8 */) {
        g_posted_sum += (int64_t)wp + lp;
        return 1;
    }
    return DefWindowProcA(hwnd, msg, wp, lp);
}

int main(void) {
    if (sizeof(WNDCLASSEXA) != 80) {
        printf("FAIL: sizeof(WNDCLASSEXA)=%zu want 80\n", sizeof(WNDCLASSEXA));
        return 1;
    }
    if (sizeof(MSG) != 48) {
        printf("FAIL: sizeof(MSG)=%zu want 48\n", sizeof(MSG));
        return 2;
    }

    void *hInst = GetModuleHandleA(NULL);
    const char *clsName = "GoccHeadlessTestWndClass";
    WNDCLASSEXA wc = { 0 };
    wc.cbSize = (uint32_t)sizeof(WNDCLASSEXA);
    wc.lpfnWndProc = (void *)test_wndproc;
    wc.hInstance = hInst;
    wc.lpszClassName = clsName;

    uint16_t atom = RegisterClassExA(&wc);
    if (atom == 0) {
        printf("FAIL: RegisterClassExA failed\n");
        return 3;
    }

    /* Hidden overlapped window (no ShowWindow call -> completely headless) */
    void *hwnd = CreateWindowExA(0, clsName, "gocc-test", 0,
                                 0, 0, 160, 120, NULL, NULL, hInst, NULL);
    if (!hwnd) {
        printf("FAIL: CreateWindowExA failed\n");
        UnregisterClassA(clsName, hInst);
        return 4;
    }

    /* Synchronous SendMessageA invokes test_wndproc directly from user32.dll */
    int64_t ret = SendMessageA(hwnd, 0x0407u, 11ULL, 9LL);
    if (ret != 42 || g_custom_hits != 1) {
        printf("FAIL: SendMessageA ret=%lld hits=%d\n", (long long)ret, g_custom_hits);
        DestroyWindow(hwnd);
        UnregisterClassA(clsName, hInst);
        return 5;
    }

    /* Asynchronous PostMessageA + PeekMessageA/DispatchMessageA pump */
    PostMessageA(hwnd, 0x0408u, 100ULL, 23LL);
    PostMessageA(hwnd, 0x0408u, 200ULL, 77LL);
    MSG m;
    while (PeekMessageA(&m, hwnd, 0, 0, 1 /* PM_REMOVE */)) {
        TranslateMessage(&m);
        DispatchMessageA(&m);
    }

    DestroyWindow(hwnd);
    UnregisterClassA(clsName, hInst);

    if (g_posted_sum != 400) {
        printf("FAIL: g_posted_sum=%lld want 400\n", (long long)g_posted_sum);
        return 6;
    }
    printf("01_window_wndproc: PASS\n");
    return 0;
}
