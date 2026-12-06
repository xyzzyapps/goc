#ifndef MINIRAY_H
#define MINIRAY_H

typedef struct Color {
    unsigned char r;
    unsigned char g;
    unsigned char b;
    unsigned char a;
} Color;

#define KEY_SPACE 32
#define KEY_RIGHT 262
#define KEY_LEFT 263

void InitWindow(int width, int height, const char *title);
void CloseWindow(void);
int WindowShouldClose(void);
void SetTargetFPS(int fps);
void BeginDrawing(void);
void EndDrawing(void);
void ClearBackground(Color color);
void DrawRectangle(int x, int y, int w, int h, Color color);
void DrawCircle(int x, int y, int radius, Color color);
void DrawText(const char *text, int x, int y, int size, Color color);
int IsKeyDown(int key);

#endif
