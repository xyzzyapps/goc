/* Headless ABI & struct-by-value test against real libraylib.dll.
 * Tests 4-byte Color, 8-byte Vector2 (two floats packed in Win64 GP reg),
 * and 16-byte Rectangle (>8 bytes passed by hidden pointer on Win64). */
#include <stdio.h>
#include <stdint.h>

typedef struct { unsigned char r, g, b, a; } Color;
typedef struct { float x, y; } Vector2;
typedef struct { float x, y, width, height; } Rectangle;

extern int ColorToInt(Color color);
extern Color GetColor(unsigned int hexValue);
extern int CheckCollisionPointRec(Vector2 point, Rectangle rec);
extern int CheckCollisionRecs(Rectangle rec1, Rectangle rec2);

int main(void) {
    Color c = { 0x12, 0x34, 0x56, 0xFF };
    int packed = ColorToInt(c);
    if ((uint32_t)packed != 0x123456FFu) {
        printf("FAIL: ColorToInt=0x%08x want 0x123456ff\n", (unsigned)packed);
        return 1;
    }

    Color back = GetColor(0xAABBCCDDu);
    if (back.r != 0xAA || back.g != 0xBB || back.b != 0xCC || back.a != 0xDD) {
        printf("FAIL: GetColor=(%u,%u,%u,%u)\n", back.r, back.g, back.b, back.a);
        return 2;
    }

    Rectangle r1 = { 10.0f, 10.0f, 50.0f, 50.0f };
    Rectangle r2 = { 40.0f, 40.0f, 50.0f, 50.0f };
    Rectangle r3 = { 200.0f, 200.0f, 10.0f, 10.0f };
    if (!CheckCollisionRecs(r1, r2) || CheckCollisionRecs(r1, r3)) {
        printf("FAIL: CheckCollisionRecs\n");
        return 3;
    }

    Vector2 inside = { 25.0f, 30.0f };
    Vector2 outside = { 5.0f, 5.0f };
    if (!CheckCollisionPointRec(inside, r1) || CheckCollisionPointRec(outside, r1)) {
        printf("FAIL: CheckCollisionPointRec\n");
        return 4;
    }

    printf("raylib_abi: PASS\n");
    return 0;
}
