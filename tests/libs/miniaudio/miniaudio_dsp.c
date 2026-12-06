/* Headless miniaudio DSP conversion test (PCM s16 <-> f32, no device I/O). */
#include <stdio.h>
#include <stdint.h>
#include <math.h>
#include "miniaudio.h"

int main(void) {
    int16_t src[4] = { 0, 16384, -16384, 32767 };
    float mid[4] = { 0 };
    int16_t dst[4] = { 0 };
    ma_pcm_s16_to_f32(mid, src, 4, ma_dither_mode_none);
    ma_pcm_f32_to_s16(dst, mid, 4, ma_dither_mode_none);
    if (fabs(mid[1] - 0.5) > 0.01 || fabs(mid[2] + 0.5) > 0.01 || dst[0] != 0 || dst[3] < 32760) {
        printf("FAIL: miniaudio PCM roundtrip\n");
        return 1;
    }
    printf("miniaudio_dsp: PASS\n");
    return 0;
}
