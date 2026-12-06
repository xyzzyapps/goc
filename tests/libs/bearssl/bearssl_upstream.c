/* Upstream BearSSL pure-C99 crypto integration test (SHA-256 + AES-128-CTR + ChaCha20-Poly1305). */
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include <bearssl.h>

static void hex_encode(const uint8_t *in, size_t n, char *out) {
    static const char hd[] = "0123456789abcdef";
    for (size_t i = 0; i < n; i++) {
        out[i * 2] = hd[in[i] >> 4];
        out[i * 2 + 1] = hd[in[i] & 0xF];
    }
    out[n * 2] = '\0';
}

int main(void) {
    /* 1. BearSSL SHA-256 ("abc") */
    br_sha256_context sc;
    br_sha256_init(&sc);
    br_sha256_update(&sc, "abc", 3);
    uint8_t dig[32];
    char hex[65];
    br_sha256_out(&sc, dig);
    hex_encode(dig, 32, hex);
    if (strcmp(hex, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") != 0) {
        printf("FAIL: br_sha256 = %s\n", hex);
        return 1;
    }

    /* 2. BearSSL AES-128-CTR round-trip */
    br_aes_ct_ctr_keys ak;
    uint8_t key16[16] = { 0x2b,0x7e,0x15,0x16,0x28,0xae,0xd2,0xa6,0xab,0xf7,0x15,0x88,0x09,0xcf,0x4f,0x3c };
    uint8_t iv[12] = { 1,2,3,4,5,6,7,8,9,10,11,12 };
    br_aes_ct_ctr_init(&ak, key16, 16);
    uint8_t msg[32];
    memcpy(msg, "BearSSL non-OpenSSL TLS via gocc", 32);
    uint8_t orig[32];
    memcpy(orig, msg, 32);
    br_aes_ct_ctr_run(&ak, iv, 1, msg, 32);
    if (memcmp(msg, orig, 32) == 0) {
        printf("FAIL: aes_ct_ctr did not encrypt\n");
        return 2;
    }
    br_aes_ct_ctr_run(&ak, iv, 1, msg, 32);
    if (memcmp(msg, orig, 32) != 0) {
        printf("FAIL: aes_ct_ctr round-trip mismatch\n");
        return 3;
    }

    /* 3. BearSSL ChaCha20-Poly1305 AEAD encrypt + decrypt + tag verify */
    uint8_t key32[32];
    for (int i = 0; i < 32; i++) key32[i] = (uint8_t)(0x80 + i);
    uint8_t aad[8] = { 'h','e','a','d','e','r','0','1' };
    uint8_t tag1[16], tag2[16];
    br_poly1305_ctmul_run(key32, iv, msg, 32, aad, 8, tag1, br_chacha20_ct_run, 1);
    if (memcmp(msg, orig, 32) == 0) {
        printf("FAIL: chacha20-poly1305 did not encrypt\n");
        return 4;
    }
    br_poly1305_ctmul_run(key32, iv, msg, 32, aad, 8, tag2, br_chacha20_ct_run, 0);
    if (memcmp(msg, orig, 32) != 0 || memcmp(tag1, tag2, 16) != 0) {
        printf("FAIL: chacha20-poly1305 decrypt/tag mismatch\n");
        return 5;
    }

    printf("bearssl_upstream: PASS\n");
    return 0;
}
