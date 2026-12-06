typedef struct Color {
    unsigned char r;
    unsigned char g;
    unsigned char b;
    unsigned char a;
} Color;

typedef struct WNDCLASSEXA {
    unsigned int cbSize;
    unsigned int style;
    void *lpfnWndProc;
    int cbClsExtra;
    int cbWndExtra;
    void *hInstance;
    void *hIcon;
    void *hCursor;
    void *hbrBackground;
    char *lpszMenuName;
    char *lpszClassName;
    void *hIconSm;
} WNDCLASSEXA;

typedef struct BITMAPINFOHEADER {
    unsigned int biSize;
    int biWidth;
    int biHeight;
    short biPlanes;
    short biBitCount;
    unsigned int biCompression;
    unsigned int biSizeImage;
    int biXPelsPerMeter;
    int biYPelsPerMeter;
    unsigned int biClrUsed;
    unsigned int biClrImportant;
} BITMAPINFOHEADER;

void *GetModuleHandleA(char *n);
void *LoadCursorA(void *i, unsigned long long id);
unsigned int RegisterClassExA(WNDCLASSEXA *c);
void *CreateWindowExA(unsigned int ex, char *cls, char *title, unsigned int style,
                      int x, int y, int w, int h, void *par, void *menu, void *inst, void *lp);
int ShowWindow(void *h, int n);
int PeekMessageA(void *msg, void *h, unsigned int min, unsigned int max, unsigned int rem);
int TranslateMessage(void *msg);
long long DispatchMessageA(void *msg);
long long DefWindowProcA(void *h, unsigned int m, unsigned long long w, long long l);
void PostQuitMessage(int c);
short GetAsyncKeyState(int vk);
void *GetDC(void *h);
int ReleaseDC(void *h, void *dc);
int DestroyWindow(void *h);
void Sleep(unsigned int ms);
void *GetProcessHeap(void);
void *HeapAlloc(void *h, unsigned int f, unsigned long long n);
int StretchDIBits(void *dc, int dx, int dy, int dw, int dh, int sx, int sy, int sw, int sh,
                  void *bits, void *bmi, unsigned int usage, unsigned int rop);

static void *hwnd;
static int shouldClose;
static int winW;
static int winH;
static int targetMs;
static unsigned int *pixels;
static char clsname[12];

long long WndProc(void *h, unsigned int msg, unsigned long long wp, long long lp) {
    if (msg == 16) {
        shouldClose = 1;
        PostQuitMessage(0);
        return 0;
    }
    if (msg == 2) {
        shouldClose = 1;
        PostQuitMessage(0);
        return 0;
    }
    return DefWindowProcA(h, msg, wp, lp);
}

void InitWindow(int width, int height, const char *title) {
    WNDCLASSEXA wc;
    void *inst;
    int i;
    winW = width;
    winH = height;
    if (winW < 1) {
        winW = 800;
    }
    if (winH < 1) {
        winH = 450;
    }
    shouldClose = 0;
    targetMs = 16;
    clsname[0] = 'g';
    clsname[1] = 'o';
    clsname[2] = 'c';
    clsname[3] = 'c';
    clsname[4] = 'w';
    clsname[5] = 0;
    inst = GetModuleHandleA(0);
    wc.cbSize = 80;
    wc.style = 3;
    wc.lpfnWndProc = WndProc;
    wc.cbClsExtra = 0;
    wc.cbWndExtra = 0;
    wc.hInstance = inst;
    wc.hIcon = 0;
    wc.hCursor = LoadCursorA(0, 32512);
    wc.hbrBackground = 0;
    wc.lpszMenuName = 0;
    wc.lpszClassName = clsname;
    wc.hIconSm = 0;
    RegisterClassExA(&wc);
    hwnd = CreateWindowExA(0, clsname, (char *)title, 282001408, 100, 100, winW + 16, winH + 39, 0, 0, inst, 0);
    ShowWindow(hwnd, 5);
    pixels = HeapAlloc(GetProcessHeap(), 8, (unsigned long long)(winW * winH * 4));
    if (pixels) {
        for (i = 0; i < winW * winH; i = i + 1) {
            pixels[i] = 0;
        }
    }
}

void CloseWindow(void) {
    if (hwnd) {
        DestroyWindow(hwnd);
        hwnd = 0;
    }
}

int WindowShouldClose(void) {
    return shouldClose;
}

void SetTargetFPS(int fps) {
    if (fps < 1) {
        fps = 60;
    }
    targetMs = 1000 / fps;
    if (targetMs < 1) {
        targetMs = 1;
    }
}

void BeginDrawing(void) {
    char msg[64];
    while (PeekMessageA(msg, 0, 0, 0, 1)) {
        TranslateMessage(msg);
        DispatchMessageA(msg);
    }
}

void EndDrawing(void) {
    BITMAPINFOHEADER bmi;
    void *dc;
    int i;
    for (i = 0; i < 40; i = i + 1) {
        ((unsigned char *)&bmi)[i] = 0;
    }
    bmi.biSize = 40;
    bmi.biWidth = winW;
    bmi.biHeight = -winH;
    bmi.biPlanes = 1;
    bmi.biBitCount = 32;
    dc = GetDC(hwnd);
    StretchDIBits(dc, 0, 0, winW, winH, 0, 0, winW, winH, pixels, &bmi, 0, 13369376);
    ReleaseDC(hwnd, dc);
    Sleep(targetMs);
}

void ClearBackground(Color color) {
    unsigned int col;
    int i;
    int n;
    col = (unsigned int)color.b | ((unsigned int)color.g << 8) | ((unsigned int)color.r << 16) | ((unsigned int)color.a << 24);
    n = winW * winH;
    if (!pixels) {
        return;
    }
    for (i = 0; i < n; i = i + 1) {
        pixels[i] = col;
    }
}

void DrawRectangle(int x, int y, int w, int h, Color color) {
    unsigned int col;
    int i;
    int j;
    int xx;
    int yy;
    col = (unsigned int)color.b | ((unsigned int)color.g << 8) | ((unsigned int)color.r << 16) | ((unsigned int)color.a << 24);
    if (!pixels) {
        return;
    }
    for (j = 0; j < h; j = j + 1) {
        yy = y + j;
        if (yy < 0) {
            continue;
        }
        if (yy >= winH) {
            break;
        }
        for (i = 0; i < w; i = i + 1) {
            xx = x + i;
            if (xx < 0) {
                continue;
            }
            if (xx >= winW) {
                break;
            }
            pixels[yy * winW + xx] = col;
        }
    }
}

void DrawCircle(int cx, int cy, int radius, Color color) {
    unsigned int col;
    int x;
    int y;
    int r2;
    col = (unsigned int)color.b | ((unsigned int)color.g << 8) | ((unsigned int)color.r << 16) | ((unsigned int)color.a << 24);
    r2 = radius * radius;
    if (!pixels) {
        return;
    }
    for (y = cy - radius; y <= cy + radius; y = y + 1) {
        if (y < 0) {
            continue;
        }
        if (y >= winH) {
            break;
        }
        for (x = cx - radius; x <= cx + radius; x = x + 1) {
            if (x < 0) {
                continue;
            }
            if (x >= winW) {
                break;
            }
            if ((x - cx) * (x - cx) + (y - cy) * (y - cy) <= r2) {
                pixels[y * winW + x] = col;
            }
        }
    }
}

void DrawText(const char *text, int x, int y, int size, Color color) {
    unsigned int col;
    int i;
    int px;
    char ch;
    col = (unsigned int)color.b | ((unsigned int)color.g << 8) | ((unsigned int)color.r << 16) | ((unsigned int)color.a << 24);
    if (!pixels || !text) {
        return;
    }
    if (size < 8) {
        size = 8;
    }
    px = x;
    i = 0;
    while (text[i]) {
        int gx;
        int gy;
        ch = text[i];
        for (gy = 0; gy < 8; gy = gy + 1) {
            for (gx = 0; gx < 6; gx = gx + 1) {
                int xx;
                int yy;
                int on;
                xx = px + gx * (size / 8);
                yy = y + gy * (size / 8);
                on = 0;
                if (ch != 32) {
                    if (((gx + gy) & 1) == 0) {
                        on = 1;
                    }
                    if (gx == 0 || gx == 5 || gy == 0 || gy == 7) {
                        on = 1;
                    }
                }
                if (on && xx >= 0 && yy >= 0 && xx < winW && yy < winH) {
                    pixels[yy * winW + xx] = col;
                }
            }
        }
        px = px + 7 * (size / 8);
        if (px > winW) {
            break;
        }
        i = i + 1;
    }
}

int IsKeyDown(int key) {
    int vk;
    vk = key;
    if (key == 263) {
        vk = 37;
    }
    if (key == 262) {
        vk = 39;
    }
    if (key == 32) {
        vk = 32;
    }
    return (GetAsyncKeyState(vk) & 32768) != 0;
}
