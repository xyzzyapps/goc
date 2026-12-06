/* Upstream Mbed TLS SHA-256 + AES-128-ECB NIST test vector verification. */
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include <mbedtls/sha256.h>
#include <mbedtls/aes.h>

static void hex_encode(const uint8_t *in, size_t n, char *out) {
    static const char hd[] = "0123456789abcdef";
    for (size_t i = 0; i < n; i++) {
        out[i * 2] = hd[in[i] >> 4];
        out[i * 2 + 1] = hd[in[i] & 0xF];
    }
    out[n * 2] = '\0';
}

int main(void) {
    /* SHA-256("abc") */
    uint8_t dig[32];
    char hex[65];
    if (mbedtls_sha256((const unsigned char *)"abc", 3, dig, 0) != 0) {
        printf("FAIL: mbedtls_sha256 rc\n");
        return 1;
    }
    hex_encode(dig, 32, hex);
    if (strcmp(hex, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") != 0) {
        printf("FAIL: mbedtls_sha256 = %s\n", hex);
        return 2;
    }

    /* NIST FIPS 197 AES-128 ECB vector */
    const uint8_t key[16] = { 0x2b,0x7e,0x15,0x16,0x28,0xae,0xd2,0xa6,0xab,0xf7,0x15,0x88,0x09,0xcf,0x4f,0x3c };
    const uint8_t pt[16]  = { 0x6b,0xc1,0xbe,0xe2,0x2e,0x40,0x9f,0x96,0xe9,0x3d,0x7e,0x11,0x73,0x93,0x17,0x2a };
    const uint8_t exp[16] = { 0x3a,0xd7,0x7b,0xb4,0x0d,0x7a,0x36,0x60,0xa8,0x9e,0xca,0xf3,0x24,0x66,0xef,0x97 };
    uint8_t ct[16], dec[16];

    mbedtls_aes_context aes;
    mbedtls_aes_init(&aes);
    mbedtls_aes_setkey_enc(&aes, key, 128);
    mbedtls_aes_crypt_ecb(&aes, MBEDTLS_AES_ENCRYPT, pt, ct);
    if (memcmp(ct, exp, 16) != 0) {
        printf("FAIL: AES-128 encrypt mismatch\n");
        return 3;
    }
    mbedtls_aes_setkey_dec(&aes, key, 128);
    mbedtls_aes_crypt_ecb(&aes, MBEDTLS_AES_DECRYPT, ct, dec);
    mbedtls_aes_free(&aes);
    if (memcmp(dec, pt, 16) != 0) {
        printf("FAIL: AES-128 decrypt mismatch\n");
        return 4;
    }

    printf("mbedtls_crypto: PASS\n");
    return 0;
}
