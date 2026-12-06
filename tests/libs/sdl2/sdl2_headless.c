/* Headless SDL2 test (SDL_VIDEODRIVER=dummy): version, RGB surface, FillRect, BlitSurface. */
#include <stdio.h>
#include <stdint.h>

typedef struct { uint8_t major, minor, patch; } SDL_version;
typedef struct { int x, y, w, h; } SDL_Rect;
typedef struct {
    uint32_t flags;
    void *format;
    int w, h, pitch;
    void *pixels;
    void *userdata;
    int locked;
    void *list_blitmap;
    SDL_Rect clip_rect;
    void *map;
    int refcount;
} SDL_Surface;

extern void SDL_GetVersion(SDL_version *ver);
extern int SDL_Init(uint32_t flags);
extern void SDL_Quit(void);
extern SDL_Surface *SDL_CreateRGBSurface(uint32_t flags, int w, int h, int depth,
                                         uint32_t rmask, uint32_t gmask, uint32_t bmask, uint32_t amask);
extern void SDL_FreeSurface(SDL_Surface *s);
extern int SDL_FillRect(SDL_Surface *dst, const SDL_Rect *rect, uint32_t color);
extern int SDL_UpperBlit(SDL_Surface *src, const SDL_Rect *srcrect, SDL_Surface *dst, SDL_Rect *dstrect);

int main(void) {
    SDL_version v = { 0, 0, 0 };
    SDL_GetVersion(&v);
    if (v.major != 2) {
        printf("FAIL: SDL_GetVersion=%u.%u.%u\n", v.major, v.minor, v.patch);
        return 1;
    }
    if (SDL_Init(0x00004000u /* SDL_INIT_EVENTS */) != 0) {
        printf("FAIL: SDL_Init\n");
        return 2;
    }

    SDL_Surface *src = SDL_CreateRGBSurface(0, 16, 16, 32, 0x00FF0000u, 0x0000FF00u, 0x000000FFu, 0xFF000000u);
    SDL_Surface *dst = SDL_CreateRGBSurface(0, 16, 16, 32, 0x00FF0000u, 0x0000FF00u, 0x000000FFu, 0xFF000000u);
    if (!src || !dst) {
        printf("FAIL: CreateRGBSurface\n");
        SDL_Quit();
        return 3;
    }

    SDL_FillRect(dst, NULL, 0xFF000000u);
    SDL_Rect box = { 2, 2, 4, 4 };
    SDL_FillRect(src, NULL, 0xFF112233u);
    SDL_UpperBlit(src, &box, dst, &box);

    uint32_t *px = (uint32_t *)dst->pixels;
    int pitch32 = dst->pitch / 4;
    uint32_t corner = px[0];
    uint32_t inside = px[3 * pitch32 + 3];

    SDL_FreeSurface(src);
    SDL_FreeSurface(dst);
    SDL_Quit();

    if (corner != 0xFF000000u || inside != 0xFF112233u) {
        printf("FAIL: pixels corner=0x%08x inside=0x%08x\n", corner, inside);
        return 4;
    }
    printf("sdl2_headless: PASS\n");
    return 0;
}
