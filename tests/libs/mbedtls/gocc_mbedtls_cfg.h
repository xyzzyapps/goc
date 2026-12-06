/* Minimal Mbed TLS config enabling portable pure-C SHA-256 and AES (no assembly/OS deps). */
#ifndef GOCC_MBEDTLS_CFG_H
#define GOCC_MBEDTLS_CFG_H
#undef MBEDTLS_AESNI_C
#undef MBEDTLS_AESCE_C
#undef MBEDTLS_PADLOCK_C
#undef MBEDTLS_HAVE_ASM
#undef MBEDTLS_PSA_CRYPTO_C
#endif
