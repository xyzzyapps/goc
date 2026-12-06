#include "miniray.h"

int main(void) {
    const int W = 800;
    const int H = 450;
    InitWindow(W, H, "Brickout - gocc");
    SetTargetFPS(60);

    int px = 350;
    int py = 420;
    int pw = 100;
    int ph = 16;
    int bx = 400;
    int by = 280;
    int vx = 5;
    int vy = -5;
    int score = 0;
    int lives = 3;

    Color bg;
    bg.r = 18;
    bg.g = 18;
    bg.b = 32;
    bg.a = 255;
    Color paddleC;
    paddleC.r = 90;
    paddleC.g = 210;
    paddleC.b = 255;
    paddleC.a = 255;
    Color ballC;
    ballC.r = 255;
    ballC.g = 220;
    ballC.b = 70;
    ballC.a = 255;
    Color brickC;
    brickC.r = 230;
    brickC.g = 70;
    brickC.b = 90;
    brickC.a = 255;
    Color ink;
    ink.r = 240;
    ink.g = 240;
    ink.b = 245;
    ink.a = 255;

    int brickOn[32];
    int i;
    for (i = 0; i < 32; i = i + 1) {
        brickOn[i] = 1;
    }

    while (!WindowShouldClose()) {
        if (IsKeyDown(KEY_LEFT)) {
            px = px - 8;
        }
        if (IsKeyDown(KEY_RIGHT)) {
            px = px + 8;
        }
        if (px < 0) {
            px = 0;
        }
        if (px > W - pw) {
            px = W - pw;
        }

        bx = bx + vx;
        by = by + vy;
        if (bx < 12) {
            bx = 12;
            vx = -vx;
        }
        if (bx > W - 12) {
            bx = W - 12;
            vx = -vx;
        }
        if (by < 28) {
            by = 28;
            vy = -vy;
        }

        if (by + 10 >= py && by <= py + ph && bx >= px && bx <= px + pw) {
            vy = -vy;
            by = py - 12;
        }

        for (i = 0; i < 32; i = i + 1) {
            if (brickOn[i]) {
                int row = i / 8;
                int col = i - row * 8;
                int x = 16 + col * 96;
                int y = 40 + row * 28;
                if (bx >= x && bx <= x + 88 && by >= y && by <= y + 22) {
                    brickOn[i] = 0;
                    vy = -vy;
                    score = score + 1;
                }
            }
        }

        if (by > H) {
            lives = lives - 1;
            bx = 400;
            by = 280;
            vx = 5;
            vy = -5;
            if (lives <= 0) {
                for (i = 0; i < 32; i = i + 1) {
                    brickOn[i] = 1;
                }
                score = 0;
                lives = 3;
            }
        }

        BeginDrawing();
        ClearBackground(bg);
        DrawRectangle(px, py, pw, ph, paddleC);
        DrawCircle(bx, by, 8, ballC);
        for (i = 0; i < 32; i = i + 1) {
            if (brickOn[i]) {
                int row = i / 8;
                int col = i - row * 8;
                DrawRectangle(16 + col * 96, 40 + row * 28, 88, 20, brickC);
            }
        }
        DrawText("LEFT/RIGHT move the paddle. Break the bricks.", 16, 8, 20, ink);
        EndDrawing();
    }

    CloseWindow();
    return 0;
}
